package cli

import (
	"runtime"
	"slices"
)

// Commands that change the system ask for the administrator's password themselves, so nobody has to type sudo (which
// also doesn't look in ~/.local/bin on many Linux systems, where the installer puts privatize). Only at a terminal:
// scripts, --json and --quiet get the message that says what to run, as before.

// interactive says whether a person is at a terminal, reading and typing.
func (a *App) interactive() bool { return a.InIsTTY && a.OutIsTTY }

// asAdmin runs args as an administrator, after sudo asks for the password. ran is false when that's not possible
// here, or it was tried already.
func (a *App) asAdmin(args []string) (code int, ran bool) {
	if !a.interactive() || a.asked || len(args) == 0 || slices.Contains(args, "--json") || slices.Contains(args, "--quiet") {
		return 0, false
	}
	a.asked = true
	defer func() { a.asked = false }()
	if a.Elevate != nil {
		return a.Elevate(args)
	}
	return runElevated(a.ctx, a.Out, args)
}

// adminCommand is how to run a privatize command that needs an administrator. At a terminal on a Mac or Linux the
// plain command is enough, since it asks for the password.
func (a *App) adminCommand(cmd string) string {
	switch {
	case runtime.GOOS == "windows":
		return "`" + typedAsAdmin() + " " + cmd + "` (in Terminal opened as administrator)"
	case a.interactive():
		return "`privatize " + cmd + "`"
	}
	return "`sudo privatize " + cmd + "`"
}
