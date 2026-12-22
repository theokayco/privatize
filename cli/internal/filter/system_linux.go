package filter

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	unitName  = "privatize-filter.service"
	unitPath  = "/etc/systemd/system/" + unitName
	dropIn    = "/etc/systemd/resolved.conf.d/privatize-filter.conf"
	linuxDir  = "/var/lib/privatize/filter"
	linuxBin  = "/usr/local/lib/privatize/privatize"
	linuxAddr = "127.0.0.77:53" // not 127.0.0.53 or .54, which systemd-resolved uses itself
)

// Dir is where the filter keeps its files.
func Dir() string { return linuxDir }

// BinaryPath is the filter's own copy of privatize, which systemd runs.
func BinaryPath() string { return linuxBin }

// SocketPath is where live and block talk to the filter.
func SocketPath() string { return "/run/privatize-filter.sock" }

// ListenAddr is where the filter answers lookups.
func ListenAddr() string { return linuxAddr }

// socketGroup is the group of the people who can use sudo, who may read the filter's lookups without a password.
func socketGroup() int {
	for _, g := range []string{"sudo", "wheel", "admin"} {
		if gr, err := user.LookupGroup(g); err == nil {
			if id, err := strconv.Atoi(gr.Gid); err == nil {
				return id
			}
		}
	}
	return -1
}

func run(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(b), err
}

// Supported says whether this computer can run the filter: it needs systemd, with systemd-resolved answering the
// computer's lookups (as on Ubuntu, Fedora and most others).
func Supported() error {
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return fmt.Errorf("%w: this computer doesn't use systemd", ErrUnsupported)
	}
	if _, err := exec.LookPath("resolvectl"); err != nil {
		return fmt.Errorf("%w: systemd-resolved isn't installed", ErrUnsupported)
	}
	if out, err := run("systemctl", "is-active", "systemd-resolved"); err != nil || strings.TrimSpace(out) != "active" {
		return fmt.Errorf("%w: systemd-resolved isn't running", ErrUnsupported)
	}
	b, err := os.ReadFile("/etc/resolv.conf")
	if err != nil || !strings.Contains(string(b), "127.0.0.53") {
		return fmt.Errorf("%w: lookups don't go through systemd-resolved (/etc/resolv.conf)", ErrUnsupported)
	}
	return nil
}

// resolvedDNS reads systemd-resolved's DNS servers: the global ones and each network link's.
func resolvedDNS() (global, links []string) {
	out, err := run("resolvectl", "dns")
	if err != nil {
		return nil, nil
	}
	for _, l := range strings.Split(out, "\n") {
		head, rest, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		var ips []string
		for _, f := range strings.Fields(rest) {
			f, _, _ = strings.Cut(f, "#") // a DNS-over-TLS server name
			ips = append(ips, f)
		}
		if strings.TrimSpace(head) == "Global" {
			global = append(global, ips...)
		} else {
			links = append(links, ips...)
		}
	}
	return global, links
}

// pointSystem sends the computer's lookups to the filter, by telling systemd-resolved to use it for every name.
// recordSystem keeps systemd-resolved's own global DNS servers in st.Saved, once, before anything changes them.
func recordSystem(st *State) error {
	if _, ok := st.Saved["global"]; !ok {
		g, _ := resolvedDNS()
		if st.Saved == nil {
			st.Saved = map[string][]string{}
		}
		var keep []string
		for _, ip := range g {
			if ip != filterIP() {
				keep = append(keep, ip)
			}
		}
		st.Saved["global"] = keep
	}
	return nil
}

func pointSystem(st *State) error {
	recordSystem(st)
	conf := "# Written by `privatize block on`; `sudo privatize block off` removes it.\n[Resolve]\nDNS=\nDNS=" + filterIP() +
		"\nDomains=~.\nDNSOverTLS=no\n"
	if err := os.MkdirAll(filepath.Dir(dropIn), 0o755); err != nil {
		return err
	}
	if err := writeAtomic(dropIn, []byte(conf), 0o644); err != nil {
		return err
	}
	if out, err := run("systemctl", "restart", "systemd-resolved"); err != nil {
		os.Remove(dropIn)
		run("systemctl", "restart", "systemd-resolved")
		return fmt.Errorf("systemctl: %v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func restoreSystem(State) error {
	if err := os.Remove(dropIn); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if out, err := run("systemctl", "restart", "systemd-resolved"); err != nil {
		return fmt.Errorf("systemctl: %v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func filterIP() string { return strings.TrimSuffix(linuxAddr, ":53") }

// systemPointed says whether lookups go to the filter, and if not, where.
func systemPointed() (bool, string) {
	g, links := resolvedDNS()
	for _, ip := range g {
		if ip == filterIP() {
			if _, err := os.Stat(dropIn); err == nil {
				return true, ip
			}
		}
	}
	if len(links) > 0 {
		return false, links[0]
	}
	return false, ""
}

// discoverUpstreams finds the network's DNS servers: each link's, as systemd-resolved has them, and any global
// ones set before the filter.
func discoverUpstreams(st State) []string {
	_, links := resolvedDNS()
	ups := toUpstreams(append(links, st.Saved["global"]...))
	if len(ups) > 0 {
		return ups
	}
	return st.Upstreams
}

func installService() error {
	unit := `# Written by ` + "`privatize block on`" + `; ` + "`sudo privatize block off`" + ` removes it.
[Unit]
Description=Privatize lookup filter (blocks data collectors)
After=network-pre.target
Before=systemd-resolved.service
StartLimitIntervalSec=0

[Service]
ExecStart=` + linuxBin + ` filter run
Restart=on-failure
RestartSec=1

[Install]
WantedBy=multi-user.target
`
	if err := writeAtomic(unitPath, []byte(unit), 0o644); err != nil {
		return err
	}
	if out, err := run("systemctl", "daemon-reload"); err != nil {
		return fmt.Errorf("systemctl: %v: %s", err, strings.TrimSpace(out))
	}
	if out, err := run("systemctl", "enable", "--now", unitName); err != nil {
		return fmt.Errorf("systemctl: %v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func restartService() error {
	if out, err := run("systemctl", "restart", unitName); err != nil {
		return fmt.Errorf("systemctl: %v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func removeService() error {
	run("systemctl", "disable", "--now", unitName)
	if err := os.Remove(unitPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	run("systemctl", "daemon-reload")
	return nil
}

func serviceRunning() bool {
	out, err := run("systemctl", "is-active", unitName)
	return err == nil && strings.TrimSpace(out) == "active"
}

// FlushCache makes systemd-resolved forget the answers it remembers.
func FlushCache() { run("resolvectl", "flush-caches") }

// LogPath is where the filter's messages go: systemd's journal.
func LogPath() string { return "journalctl -u " + unitName }

// Where Linux keeps certificates to trust: Debian and Ubuntu, then Fedora, Arch and others.
var caStores = []struct{ dir, file, update string }{
	{"/usr/local/share/ca-certificates", "privatize-block-page.crt", "update-ca-certificates"},
	{"/etc/pki/ca-trust/source/anchors", "privatize-block-page.pem", "update-ca-trust"},
	{"/etc/ca-certificates/trust-source/anchors", "privatize-block-page.pem", "update-ca-trust"},
}

// trustCA has Linux trust the block page's certificate authority: the system's list, and the NSS database that
// Chrome and Firefox read in the home folder of the person who ran sudo, when certutil is installed.
func trustCA(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	done := false
	for _, s := range caStores {
		if fi, err := os.Stat(s.dir); err != nil || !fi.IsDir() {
			continue
		}
		if _, err := exec.LookPath(s.update); err != nil {
			continue
		}
		if err := writeAtomic(filepath.Join(s.dir, s.file), b, 0o644); err != nil {
			return err
		}
		if out, err := run(s.update); err != nil {
			return fmt.Errorf("%s: %v: %s", s.update, err, strings.TrimSpace(out))
		}
		done = true
		break
	}
	if !done {
		return errors.New("this Linux keeps trusted certificates somewhere privatize doesn't know")
	}
	nssUser(func(db, user string) {
		run("sudo", "-u", user, "certutil", "-d", "sql:"+db, "-A", "-t", "C,,", "-n", PageCAName, "-i", path)
	})
	return nil
}

func untrustCA(path string) error {
	for _, s := range caStores {
		p := filepath.Join(s.dir, s.file)
		if _, err := os.Stat(p); err == nil {
			if err := os.Remove(p); err != nil {
				return err
			}
			run(s.update)
		}
	}
	nssUser(func(db, user string) { run("sudo", "-u", user, "certutil", "-d", "sql:"+db, "-D", "-n", PageCAName) })
	return nil
}

// nssUser runs fn with the NSS database of the person who ran sudo, if there is one and certutil is installed.
func nssUser(fn func(db, user string)) {
	user := os.Getenv("SUDO_USER")
	if user == "" || user == "root" {
		return
	}
	if _, err := exec.LookPath("certutil"); err != nil {
		return
	}
	out, err := run("getent", "passwd", user)
	if err != nil {
		return
	}
	f := strings.Split(strings.TrimSpace(out), ":")
	if len(f) < 6 {
		return
	}
	db := filepath.Join(f[5], ".pki", "nssdb")
	if _, err := os.Stat(db); err != nil {
		return
	}
	fn(db, user)
}

// addPageAddress puts the block page's address on the loopback interface.
func addPageAddress() error {
	if out, err := run("ip", "addr", "add", PageAddr+"/32", "dev", "lo"); err != nil && !strings.Contains(out, "File exists") {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func removePageAddress() { run("ip", "addr", "del", PageAddr+"/32", "dev", "lo") }
