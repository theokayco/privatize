//go:build darwin || linux

package cli

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func script(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// Stand-ins for sudo and tcpdump: the real ones need an administrator.
func TestCaptureStartsReadsAndStops(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root goes without sudo")
	}
	old := sudo
	defer func() { sudo = old }()
	sudo = script(t, "sudo", `[ "$1" = -n ] && [ "$2" = -- ] || exit 9; shift 2; exec "$@"`)
	dump := script(t, "tcpdump", `echo "tcpdump: listening on all" >&2
echo "12:00:00.1 IP 10.0.0.2.5 > 1.1.1.1.53: 7+ A? graph.facebook.com. (36)"
exec sleep 60`)
	out, stop, exited, err := startCapture(dump, "-l")
	if err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	if e, ok := parseTcpdump(line, time.Now()); !ok || e.Host != "graph.facebook.com" {
		t.Errorf("read %q", line)
	}
	began := time.Now()
	stop()
	stop() // twice is fine
	if d := time.Since(began); d > time.Second {
		t.Error("slow to stop:", d)
	}
	if msg := exited(); msg != "" {
		t.Error("complained:", msg)
	}

	bad := script(t, "tcpdump", `echo "tcpdump: all: You don't have permission to capture" >&2; exit 1`)
	_, stop, exited, err = startCapture(bad)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if msg := exited(); !strings.Contains(msg, "permission") {
		t.Errorf("reason lost: %q", msg)
	}
}

// The blocker runs `privatize block add --stdin` through sudo -n; this sudo stands in by echoing each name back as
// added, and the other one says no, as sudo does when it no longer remembers the password.
func TestLiveBlockerAddsAndSaysWhenItCant(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root goes without sudo")
	}
	old := sudo
	defer func() { sudo = old }()
	sudo = script(t, "sudo", `[ "$1" = -n ] && [ "$2" = -- ] && [ "$4" = block ] && [ "$5" = add ] && [ "$6" = --stdin ] || exit 9; exec cat`)
	a, _, _ := newApp(t, "")
	ctx := t.Context()
	a.startLiveBlocker(ctx)
	if note := a.sendToBlocker(ctx, []string{"metrics.example.com", "us-cds.taboola.com"}); note != "" {
		t.Fatal(note)
	}
	for _, want := range []string{"metrics.example.com", "us-cds.taboola.com"} {
		select {
		case got := <-a.blockerAdded():
			if got != want {
				t.Errorf("added %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("nothing came back")
		}
	}
	a.stopLiveBlocker()

	sudo = script(t, "sudo", `echo "sudo: a password is required" >&2; exit 1`)
	b, _, _ := newApp(t, "")
	b.startLiveBlocker(ctx)
	time.Sleep(200 * time.Millisecond)
	if note := b.sendToBlocker(ctx, []string{"metrics.example.com"}); !strings.Contains(note, "block add metrics.example.com") {
		t.Errorf("note = %q", note)
	}
	if b.blockerAdded() != nil {
		t.Error("a failed blocker still delivers")
	}
	b.stopLiveBlocker()
}
