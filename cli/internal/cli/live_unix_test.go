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
