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
	if s := out.String(); !strings.Contains(s, "also left a backup list in "+file) || !strings.Contains(s, a.adminCommand("block off")) {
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

// While the app blocks, the menu offers to open it instead of turning blocking off.
func TestMenuWhileTheAppBlocks(t *testing.T) {
	a, _, _ := newApp(t, "")
	var labels []string
	for _, it := range a.homeItems(homeState{blocking: true, app: true}) {
		labels = append(labels, it.label+" "+it.about)
	}
	s := strings.Join(labels, "\n")
	if !strings.Contains(s, "Open the app") || strings.Contains(s, "Turn blocking off") || strings.Contains(s, "hosts file") {
		t.Errorf("menu:\n%s", s)
	}
	opened := false
	openPrivatizeApp = func() error { opened = true; return nil }
	a.homeDo("app", homeState{blocking: true, app: true})
	if !opened {
		t.Error("didn't open the app")
	}
}

// No line of live's screen is wider than the window, at any width, with colour on, big numbers, a company picked
// and suggestions waiting.
func TestLiveFitsEveryWidth(t *testing.T) {
	v := testView(t, true)
	v.here = true
	v.setBlocking(true, 167288, map[string]bool{"graph.facebook.com": true})
	for i := 0; i < 1234; i++ {
		v.add(logs.Event{Time: liveStart, Host: "graph.facebook.com", Type: "A"}, liveStart)
	}
	v.add(logs.Event{Time: liveStart, Host: "us-cds.taboola.com", Type: "A"}, liveStart)
	v.add(logs.Event{Time: liveStart, Host: "analytics.example-shop.com", Type: "A"}, liveStart)
	v.shown = 1234
	for _, sel := range []bool{false, true} {
		if sel {
			v.key("down")
		}
		for w := 40; w <= 130; w++ {
			for _, l := range v.frame(w, 30, liveStart.Add(2*time.Hour)) {
				if visibleLen(l) > w {
					t.Fatalf("width %d: a line is %d wide: %q", w, visibleLen(l), l)
				}
			}
		}
	}
	if got := truncate("\x1b[2mfrom 17 data collectors\x1b[0m · 3 got through", 10); visibleLen(got) != 10 || !strings.HasSuffix(got, "\x1b[0m") {
		t.Errorf("truncate with colour: %q (%d)", got, visibleLen(got))
	}
}
