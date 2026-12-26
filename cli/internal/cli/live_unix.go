//go:build darwin || linux

package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const liveSupported = true

func stty(args ...string) (string, error) {
	c := exec.Command("stty", args...)
	c.Stdin = os.Stdin
	b, err := c.Output()
	return strings.TrimSpace(string(b)), err
}

// rawTerminal reads keys one at a time without showing them, and returns what puts the terminal back.
// Ctrl-C keeps working; Ctrl-Z is off because it would leave the shell on the live screen.
func rawTerminal() (func(), error) {
	saved, err := stty("-g")
	if err != nil {
		return nil, err
	}
	// min 0 time 1: a read gives up after a tenth of a second without a key, so live can stop its reader.
	if _, err := stty("-icanon", "-echo", "min", "0", "time", "1", "susp", "undef"); err != nil {
		return nil, err
	}
	return func() { stty(saved) }, nil
}

func windowWidth() int { w, _ := terminalSize(); return w }

func terminalSize() (w, h int) {
	var ws struct{ Row, Col, X, Y uint16 }
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, os.Stdout.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&ws)))
	if e != 0 || ws.Col == 0 || ws.Row == 0 {
		return 80, 24
	}
	return int(ws.Col), int(ws.Row)
}

var sudo = "/usr/bin/sudo" // a full path, so nothing earlier in PATH can stand in for it; tests swap it

// sudoLogin asks for the password with sudo's own prompt; privatize never sees it.
func sudoLogin(ctx context.Context) error {
	c := exec.CommandContext(ctx, sudo, "-v")
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Run()
}

// startCapture runs tcpdump, through sudo unless already root. exited waits for it and returns its last complaint.
func startCapture(path string, args ...string) (out io.Reader, stop func(), exited func() string, err error) {
	name, argv := path, args
	root := os.Geteuid() == 0
	if !root {
		name, argv = sudo, append([]string{"-n", "--", path}, args...)
	}
	c := exec.Command(name, argv...)
	// Its own process group: Ctrl-C reaches privatize only, and sudo leaves the terminal's settings alone.
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var errs bytes.Buffer
	c.Stderr = &errs
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, nil, nil, err
	}
	c.Stdout = pw
	if err := c.Start(); err != nil {
		pr.Close()
		pw.Close()
		return nil, nil, nil, err
	}
	pw.Close()
	done := make(chan struct{})
	go func() { c.Wait(); close(done) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			if root {
				c.Process.Signal(syscall.SIGTERM)
			} else {
				// sudo passes a signal it gets on to tcpdump, so no password is needed; the sudo kill is for a
				// sudo that doesn't.
				c.Process.Signal(syscall.SIGTERM)
				exec.Command(sudo, "-n", "--", "/bin/kill", strconv.Itoa(c.Process.Pid)).Run()
			}
			pr.Close() // if the kill didn't work, tcpdump ends by itself at its next line
			select {
			case <-done:
			case <-time.After(2 * time.Second):
			}
		})
	}
	exited = func() string {
		<-done
		msg := ""
		for _, l := range strings.Split(errs.String(), "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.Contains(l, "listening on") && !strings.Contains(l, "verbose output") && !strings.Contains(l, "packets ") && !strings.Contains(l, "data link type") {
				msg = strings.TrimPrefix(l, "tcpdump: ")
			}
		}
		return msg
	}
	return pr, stop, exited, nil
}

// rawKeys is rawTerminal for the menu: Ctrl-C arrives as a key too, so leaving the menu puts the terminal back.
// consoleColors is for Windows; a Mac or Linux terminal reads colour codes already.
func consoleColors() bool { return true }

func rawKeys() (func(), error) {
	saved, err := stty("-g")
	if err != nil {
		return nil, err
	}
	if _, err := stty("-icanon", "-echo", "-isig", "min", "1", "time", "0"); err != nil {
		return nil, err
	}
	return func() { stty(saved) }, nil
}

// rawScreen is rawKeys with a read that gives up after a tenth of a second, so the menu screen can move.
func rawScreen() (func(), error) {
	saved, err := stty("-g")
	if err != nil {
		return nil, err
	}
	if _, err := stty("-icanon", "-echo", "-isig", "min", "0", "time", "1"); err != nil {
		return nil, err
	}
	return func() { stty(saved) }, nil
}

// runElevated runs privatize itself through sudo, by its full path (sudo doesn't look in the person's own folders).
// The password prompt is sudo's; privatize never sees it. ran is false when privatize is already root.
func runElevated(ctx context.Context, out io.Writer, args []string) (code int, ran bool) {
	if os.Geteuid() == 0 {
		return 0, false
	}
	exe, err := os.Executable()
	if err != nil {
		return 0, false
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	fmt.Fprintf(out, "This changes a system setting, so your %s asks for your password.\n", systemName())
	c := exec.CommandContext(ctx, sudo, append([]string{"--", exe}, args...)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = c.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return ExitOK, true
	case errors.As(err, &ee):
		return ee.ExitCode(), true
	}
	fmt.Fprintln(out, "Couldn't ask for an administrator:", err)
	return ExitInput, true
}

// elevatedCommand runs privatize itself as administrator, through sudo -n (the password was just given) unless
// already root, in its own process group so Ctrl-C reaches live only.
func elevatedCommand(exe string, args ...string) (*exec.Cmd, error) {
	var c *exec.Cmd
	if os.Geteuid() == 0 {
		c = exec.Command(exe, args...)
	} else {
		c = exec.Command(sudo, append([]string{"-n", "--", exe}, args...)...)
	}
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return c, nil
}

// blockerCommand runs `privatize block add --stdin` as administrator, through sudo unless already root. -n: sudo
// remembers the password live just asked for, and if it doesn't, this fails instead of asking on the live screen.
func blockerCommand(exe, hostsFile string) (*exec.Cmd, error) {
	args := []string{"block", "add", "--stdin"}
	if hostsFile != "" { // one named (tests do); otherwise block add picks the filter or the hosts file itself
		args = append(args, "--hosts", hostsFile)
	}
	var c *exec.Cmd
	if os.Geteuid() == 0 {
		c = exec.Command(exe, args...)
	} else {
		c = exec.Command(sudo, append([]string{"-n", "--", exe}, args...)...)
	}
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Ctrl-C stops live, which then closes this one's input
	return c, nil
}
