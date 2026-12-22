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
