package filter

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	counterLabel = "app.privatize.cli.counter"
	counterPlist = "/Library/LaunchDaemons/" + counterLabel + ".plist"
)

// Variables only so a test build can use a folder of its own (-ldflags -X); nothing else changes them.
var (
	counterDir    = "/Library/Application Support/Privatize/Counter"
	counterSocket = "/var/run/privatize-counter.sock"
)

// CounterDir is where the counter keeps its files.
func CounterDir() string { return counterDir }

// CounterBinary is the counter's own copy of privatize.
func CounterBinary() string { return filepath.Join(CounterDir(), "privatize") }

// CounterSocket is where live and the menu read the counter.
func CounterSocket() string { return counterSocket }

func installCounterService() error {
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + counterLabel + `</string>
	<key>ProgramArguments</key>
	<array><string>` + CounterBinary() + `</string><string>filter</string><string>count</string></array>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
	<key>ThrottleInterval</key><integer>10</integer>
	<key>ProcessType</key><string>Background</string>
	<key>StandardErrorPath</key><string>` + filepath.Join(CounterDir(), "counter.log") + `</string>
</dict>
</plist>
`
	if err := writeAtomic(counterPlist, []byte(plist), 0o644); err != nil {
		return err
	}
	run("/bin/launchctl", "bootout", "system/"+counterLabel)
	if out, err := run("/bin/launchctl", "bootstrap", "system", counterPlist); err != nil {
		return fmt.Errorf("launchctl: %v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

func removeCounterService() error {
	run("/bin/launchctl", "bootout", "system/"+counterLabel)
	if err := os.Remove(counterPlist); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
