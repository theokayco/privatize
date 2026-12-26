package filter

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	counterUnit     = "privatize-counter.service"
	counterUnitPath = "/etc/systemd/system/" + counterUnit
)

// Variables only so a test build can use a folder of its own (-ldflags -X); nothing else changes them.
var (
	counterDir    = "/var/lib/privatize/counter"
	counterSocket = "/run/privatize-counter.sock"
)

// CounterDir is where the counter keeps its files.
func CounterDir() string { return counterDir }

// CounterBinary is the counter's own copy of privatize.
func CounterBinary() string { return filepath.Join(CounterDir(), "privatize") }

// CounterSocket is where live and the menu read the counter.
func CounterSocket() string { return counterSocket }

func installCounterService() error {
	unit := `# Written by ` + "`privatize count on`" + `; ` + "`sudo privatize count off`" + ` removes it.
[Unit]
Description=Privatize counter (counts tracking requests, changes nothing)
After=network.target

[Service]
ExecStart=` + CounterBinary() + ` filter count
Restart=on-failure
RestartSec=10
Nice=10

[Install]
WantedBy=multi-user.target
`
	if err := writeAtomic(counterUnitPath, []byte(unit), 0o644); err != nil {
		return err
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", counterUnit}, {"restart", counterUnit}} {
		if out, err := run("systemctl", args...); err != nil {
			return fmt.Errorf("systemctl: %v: %s", err, strings.TrimSpace(out))
		}
	}
	return nil
}

func removeCounterService() error {
	run("systemctl", "disable", "--now", counterUnit)
	if err := os.Remove(counterUnitPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	run("systemctl", "daemon-reload")
	return nil
}
