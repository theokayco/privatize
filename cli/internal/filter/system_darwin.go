package filter

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	launchLabel = "app.privatize.cli.filter"
	plistPath   = "/Library/LaunchDaemons/" + launchLabel + ".plist"
	macDir      = "/Library/Application Support/Privatize/Filter"
)

// Dir is where the filter keeps its files.
func Dir() string { return macDir }

// BinaryPath is the filter's own copy of privatize, which the system runs (so updating or removing the privatize
// you type doesn't stop it).
func BinaryPath() string { return filepath.Join(macDir, "privatize") }

// SocketPath is where live and block talk to the filter.
func SocketPath() string { return "/var/run/privatize-filter.sock" }

// ListenAddr is where the filter answers lookups.
func ListenAddr() string { return "127.0.0.1:53" }

func socketGroup() int { return 80 } // admin: the people who can use sudo

// Supported says whether this Mac can run the filter.
func Supported() error {
	for _, p := range []string{"/usr/sbin/networksetup", "/bin/launchctl", "/usr/sbin/scutil", "/usr/sbin/ipconfig"} {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("%w: %s is missing", ErrUnsupported, p)
		}
	}
	return nil
}

func run(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(b), err
}

// services lists the Mac's network services that are switched on (Wi-Fi, Ethernet, …).
func services(withOff bool) ([]string, error) {
	out, err := run("/usr/sbin/networksetup", "-listallnetworkservices")
	if err != nil {
		return nil, fmt.Errorf("networksetup: %v: %s", err, strings.TrimSpace(out))
	}
	var list []string
	for i, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if i == 0 && strings.Contains(l, "asterisk") || l == "" {
			continue
		}
		if strings.HasPrefix(l, "*") { // switched off
			if !withOff {
				continue
			}
			l = strings.TrimSpace(strings.TrimPrefix(l, "*"))
		}
		list = append(list, l)
	}
	return list, nil
}

// serviceDNS is a service's own DNS servers; none means it takes them from the network.
func serviceDNS(svc string) ([]string, error) {
	out, err := run("/usr/sbin/networksetup", "-getdnsservers", svc)
	if err != nil {
		return nil, fmt.Errorf("networksetup: %v: %s", err, strings.TrimSpace(out))
	}
	var ips []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); net.ParseIP(l) != nil {
			ips = append(ips, l)
		}
	}
	return ips, nil
}

func setServiceDNS(svc string, ips []string) error {
	args := append([]string{"-setdnsservers", svc}, ips...)
	if len(ips) == 0 {
		args = append(args, "Empty")
	}
	if out, err := run("/usr/sbin/networksetup", args...); err != nil {
		return fmt.Errorf("networksetup: %v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func filterIP() string { h, _, _ := net.SplitHostPort(ListenAddr()); return h }

// recordSystem keeps each network service's own DNS servers in st.Saved, once, before anything changes them: so
// the filter forwards to the servers the user chose, and off puts them back.
func recordSystem(st *State) error {
	list, err := services(false)
	if err != nil {
		return err
	}
	if st.Saved == nil {
		st.Saved = map[string][]string{}
	}
	for _, svc := range list {
		if _, ok := st.Saved[svc]; ok {
			continue
		}
		cur, err := serviceDNS(svc)
		if err != nil {
			continue
		}
		if len(cur) == 1 && cur[0] == filterIP() {
			cur = nil
		}
		st.Saved[svc] = cur
	}
	return nil
}

// pointSystem sends the Mac's lookups to the filter: each network service's DNS server becomes 127.0.0.1. What
// each had before is kept in st.Saved, once, so turning blocking on again doesn't forget it.
func pointSystem(st *State) error {
	if err := recordSystem(st); err != nil {
		return err
	}
	list, err := services(false)
	if err != nil {
		return err
	}
	done := 0
	var last error
	for _, svc := range list {
		if _, ok := st.Saved[svc]; !ok {
			continue // its DNS couldn't be read, so it couldn't be put back: leave it alone
		}
		if err := setServiceDNS(svc, []string{filterIP()}); err != nil {
			last = err
			continue
		}
		done++
	}
	if done == 0 {
		if last == nil {
			last = errors.New("this Mac has no network service switched on")
		}
		return last
	}
	return nil
}

// restoreSystem puts back each service's own DNS servers, as they were before the filter: only where the filter's
// address is still the service's DNS, so a change the user made since stays. Switched-off services are included,
// so one switched back on later doesn't point at a filter that's gone.
func restoreSystem(st State) error {
	list, err := services(true)
	if err != nil {
		return err
	}
	var last error
	for _, svc := range list {
		cur, err := serviceDNS(svc)
		if err != nil {
			if _, ok := st.Saved[svc]; ok {
				last = err
			}
			continue
		}
		if !(len(cur) == 1 && cur[0] == filterIP()) {
			continue // not pointed at the filter: the filter didn't set it, or the user changed it since
		}
		if err := setServiceDNS(svc, st.Saved[svc]); err != nil { // none saved: back to the network's own
			last = err
		}
	}
	return last
}

var reNameserver = regexp.MustCompile(`nameserver\[0\]\s*:\s*(\S+)`)

// systemPointed says whether the Mac's lookups go to the filter, and if not, where.
func systemPointed() (bool, string) {
	out, err := run("/usr/sbin/scutil", "--dns")
	if err != nil {
		return false, ""
	}
	// The first resolver is the one most lookups use.
	m := reNameserver.FindStringSubmatch(out)
	if m == nil {
		return false, ""
	}
	return m[1] == filterIP(), m[1]
}

var (
	reIface      = regexp.MustCompile(`interface:\s*(\S+)`)
	reDHCPDNS    = regexp.MustCompile(`domain_name_server \(ip_mult\): \{([^}]*)\}`)
	reServiceDev = regexp.MustCompile(`\(\d+\)\s+(.+)\n\(Hardware Port: [^,]*, Device: ([^)]*)\)`)
)

// discoverUpstreams finds the network's own DNS servers: those set on the service in use before the filter, or the
// ones the network gives out (DHCP). The last ones that worked are the fallback.
func discoverUpstreams(st State) []string {
	var ips []string
	if out, err := run("/sbin/route", "-n", "get", "default"); err == nil {
		if m := reIface.FindStringSubmatch(out); m != nil {
			iface := m[1]
			if order, err := run("/usr/sbin/networksetup", "-listnetworkserviceorder"); err == nil {
				for _, sm := range reServiceDev.FindAllStringSubmatch(order, -1) {
					if strings.TrimSpace(sm[2]) == iface {
						ips = append(ips, st.Saved[strings.TrimPrefix(strings.TrimSpace(sm[1]), "*")]...)
					}
				}
			}
			if len(ips) == 0 {
				if pkt, err := run("/usr/sbin/ipconfig", "getpacket", iface); err == nil {
					if dm := reDHCPDNS.FindStringSubmatch(pkt); dm != nil {
						for _, ip := range strings.Split(dm[1], ",") {
							ips = append(ips, strings.TrimSpace(ip))
						}
					}
				}
			}
		}
	}
	if ups := toUpstreams(ips); len(ups) > 0 {
		return ups
	}
	return st.Upstreams
}

func writeService() error {
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + launchLabel + `</string>
	<key>ProgramArguments</key>
	<array><string>` + BinaryPath() + `</string><string>filter</string><string>run</string></array>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
	<key>ThrottleInterval</key><integer>1</integer>
	<key>StandardErrorPath</key><string>` + filepath.Join(macDir, "filter.log") + `</string>
</dict>
</plist>
`
	return writeAtomic(plistPath, []byte(plist), 0o644)
}

// installService starts the filter now and whenever the Mac starts, and restarts it if it stops.
func installService() error {
	if err := writeService(); err != nil {
		return err
	}
	run("/bin/launchctl", "bootout", "system/"+launchLabel)
	if out, err := run("/bin/launchctl", "bootstrap", "system", plistPath); err != nil {
		return fmt.Errorf("launchctl: %v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func restartService() error {
	if out, err := run("/bin/launchctl", "kickstart", "-k", "system/"+launchLabel); err != nil {
		return fmt.Errorf("launchctl: %v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func removeService() error {
	run("/bin/launchctl", "bootout", "system/"+launchLabel)
	if err := os.Remove(plistPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func serviceRunning() bool {
	out, err := run("/bin/launchctl", "print", "system/"+launchLabel)
	return err == nil && strings.Contains(out, "state = running")
}

// FlushCache makes the Mac forget the answers it remembers. With a small hosts file this is quick.
func FlushCache() {
	run("/usr/bin/dscacheutil", "-flushcache")
	run("/usr/bin/killall", "-HUP", "mDNSResponder")
}

// LogPath is the filter's own log.
func LogPath() string { return filepath.Join(macDir, "filter.log") }

// trustCA has macOS trust the block page's certificate authority, for every user (macOS asks for an
// administrator's approval), and keeps its key out of Time Machine.
func trustCA(path string) error {
	untrustCA(path) // an older one of the same name
	// macOS may ask for an administrator's approval in a window: time for that.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "security", "add-trusted-cert", "-d", "-r", "trustRoot", "-k", "/Library/Keychains/System.keychain", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	run("tmutil", "addexclusion", filepath.Join(macDir, pageKeyFile))
	return nil
}

// untrustCA removes it from the system keychain and its trust settings.
func untrustCA(path string) error {
	run("security", "remove-trusted-cert", "-d", path)
	fp := caFingerprint(path)
	if fp == "" {
		return nil
	}
	if out, err := run("security", "delete-certificate", "-Z", fp, "/Library/Keychains/System.keychain"); err != nil &&
		!strings.Contains(out, "could not be found") && !strings.Contains(out, "Unable to delete") {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(out))
	}
	if out, _ := run("security", "find-certificate", "-Z", "-a", "-c", PageCAName, "/Library/Keychains/System.keychain"); strings.Contains(out, fp) {
		return errors.New("it's still in the system keychain")
	}
	return nil
}

// addPageAddress puts the block page's address on the loopback interface (until the Mac restarts; the filter
// adds it again when it starts).
func addPageAddress() error {
	if out, err := run("ifconfig", "lo0", "alias", PageAddr, "netmask", "255.255.255.255"); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func removePageAddress() { run("ifconfig", "lo0", "-alias", PageAddr) }
