//go:build darwin || linux

package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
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
	if _, err := stty("-icanon", "-echo", "min", "1", "time", "0", "susp", "undef"); err != nil {
		return nil, err
	}
	return func() { stty(saved) }, nil
}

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
