package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/hosts"
	"github.com/theokayco/privatize/cli/internal/logs"
)

// While the Privatize app's VPN blocks, block says so and starts nothing.
func TestBlockWhileTheAppBlocks(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("as root this would change the computer")
	}
	file := filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(file, []byte("127.0.0.1 localhost\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, out, _ := newApp(t, "")
	if code := a.blockAppOn(file, blockOpts{}); code != ExitOK {
		t.Fatal(code)
	}
	if s := out.String(); !strings.Contains(s, "The Privatize app is already blocking") || !strings.Contains(s, "privatize live") {
		t.Errorf("on:\n%s", s)
	}
	if b, _ := os.ReadFile(file); string(b) != "127.0.0.1 localhost\n" {
		t.Errorf("hosts file changed: %q", b)
	}

	a, out, _ = newApp(t, "")
	a.blockAppStatus(file, false)
	if s := out.String(); !strings.Contains(s, "Blocking is on: the Privatize app blocks") || strings.Contains(s, "also left") {
		t.Errorf("status:\n%s", s)
	}

	a, out, _ = newApp(t, "")
	a.blockAppOff(file, false)
	if s := out.String(); !strings.Contains(s, "isn't blocking anything itself") || !strings.Contains(s, "turn that off in the app") {
		t.Errorf("off:\n%s", s)
	}

	// A backup list left in the hosts file is named, and removing it needs an administrator.
	list := append([]byte("127.0.0.1 localhost\n"), hosts.Section([]string{"x.doubleclick.net"}, hosts.Info{Lists: "2026-12-14"}, false)...)
	if err := os.WriteFile(file, list, 0o644); err != nil {
		t.Fatal(err)
	}
	a, out, _ = newApp(t, "")
	a.blockAppStatus(file, false)
	if s := out.String(); !strings.Contains(s, "also left a backup list in "+file) || !strings.Contains(s, "sudo privatize block off") {
		t.Errorf("status with a backup list:\n%s", s)
	}
	a, _, errb := newApp(t, "")
	if code := a.blockAppOn(file, blockOpts{}); code == ExitOK || !strings.Contains(errb.String(), "needs an administrator") {
		t.Errorf("removed a backup list without an administrator: %d %s", code, errb.String())
	}
}

// Live counts what the app's lists cover as blocked, and doesn't try to add to the block itself.
func TestLiveWhileTheAppBlocks(t *testing.T) {
	v := testView(t, false)
	v.here = true
	v.setBlocking(true, 167288, nil)
	r := filter.NewRules()
	r.AddDomain("taboola.com", filter.WhyList)
	v.appMatch = func(h string) bool { b, _ := r.Blocked(h); return b }
	v.addNote = appNote
	v.add(logs.Event{Time: liveStart, Host: "us-cds.taboola.com", Type: "A"}, liveStart)
	v.add(logs.Event{Time: liveStart, Host: "graph.facebook.com", Type: "A"}, liveStart.Add(time.Second))
	v.step(liveStart)
	f := strings.Join(v.frame(110, 30, liveStart), "\n")
	if !strings.Contains(f, "tracking request blocked") || !strings.Contains(f, "1 got through") || !strings.Contains(f, appNote) {
		t.Errorf("not counted as the app's:\n%s", f)
	}
	if len(v.pending) != 0 {
		t.Errorf("tried to add to the block while the app blocks: %v", v.pending)
	}
}
