package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/hosts"
)

// appBlocking says whether the Privatize app blocks on this computer: its VPN answers the lookups. On a Mac with the
// app on, block leaves the blocking to it, and live shows what it blocks. A variable so tests can say.
var appBlocking = filter.AppBlocking

// appNote is live's footer while the app blocks.
const appNote = "The Privatize app blocks them"

// blockAppOn is block on (or update) while the app blocks: nothing to start. What privatize left from before (the
// filter, or the list in the hosts file) isn't needed, so it goes.
func (a *App) blockAppOn(file string, o blockOpts) int {
	content, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return a.hostsProblem(file, err, "on")
	}
	_, hostsOn := hosts.Read(content)
	installed := filter.Installed()
	if hostsOn || installed {
		sub := "on"
		if o.updating {
			sub = "update"
		}
		if code := a.needRoot(sub); code >= 0 {
			return code
		}
	}
	if !o.quiet {
		fmt.Fprintf(a.Out, "The Privatize app is already blocking data collectors on %s, for every app and browser, so there's nothing more to turn on.\n", thisComputerInText())
	}
	if installed {
		if err := filter.Uninstall(); err != nil {
			fmt.Fprintln(a.Err, "The Privatize filter couldn't be removed:", err)
		} else if !o.quiet {
			fmt.Fprintln(a.Out, "The Privatize filter isn't needed while the app blocks, so it was stopped and removed.")
		}
	}
	if hostsOn {
		if err := hosts.Write(file, hosts.Replace(content, nil)); err != nil {
			fmt.Fprintln(a.Err, "The backup list is still in the hosts file:", err)
		} else {
			filter.FlushCache()
			if !o.quiet {
				fmt.Fprintf(a.Out, "The backup list privatize wrote in %s isn't needed while the app blocks, so it was removed.\n", file)
			}
		}
	}
	if !o.quiet {
		fmt.Fprintln(a.Out, a.dim("See what it blocks with: `privatize live`"))
	}
	return ExitOK
}

// blockAppOff is block off while the app blocks: privatize's own blocking goes, and the app's stays, which says so.
func (a *App) blockAppOff(file string, quiet bool) int {
	content, _ := os.ReadFile(file)
	_, hostsOn := hosts.Read(content)
	code := ExitOK
	switch {
	case filter.Installed():
		code = a.blockFilterOff(file, quiet)
	case hostsOn:
		code = a.blockOff(file, quiet)
	default:
		if !quiet {
			fmt.Fprintln(a.Out, "privatize isn't blocking anything itself.")
		}
	}
	if !quiet && code == ExitOK {
		fmt.Fprintf(a.Out, "The Privatize app is still blocking on %s; turn that off in the app.\n", thisComputerInText())
	}
	return code
}

// blockAppStatus is block status while the app blocks.
func (a *App) blockAppStatus(file string, asJSON bool) int {
	content, _ := os.ReadFile(file)
	_, hostsOn := hosts.Read(content)
	installed := filter.Installed()
	if asJSON {
		return a.writeJSON(map[string]any{"on": true, "mode": "app", "hosts_list": hostsOn, "filter_installed": installed})
	}
	fmt.Fprintf(a.Out, "Blocking is on: the Privatize app blocks data collectors on %s, for every app and browser.\n", thisComputerInText())
	if hostsOn || installed {
		what := "the Privatize filter"
		if hostsOn {
			what = "a backup list in " + file
		}
		fmt.Fprintf(a.Out, "privatize also left %s, which isn't needed while the app blocks. Remove it with: %s\n", what, a.adminCommand("block off"))
	}
	fmt.Fprintln(a.Out, a.dim("See what it blocks with: `privatize live`"))
	return ExitOK
}
