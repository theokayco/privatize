package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/theokayco/privatize/cli/internal/config"
)

// homeApp is an App on a pretend terminal: keys come from stdin, the hosts file is a temporary one.
func homeApp(t *testing.T, keys string, welcomed bool) (*App, *syncBuf) {
	t.Helper()
	a, out, _ := newApp(t, keys)
	a.InIsTTY, a.OutIsTTY, a.Width = true, true, 100
	a.Raw = func() (func(), error) { return func() {}, nil }
	a.HostsFile = filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(a.HostsFile, []byte("127.0.0.1 localhost\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if welcomed {
		if err := config.Save(config.Config{Welcomed: true}); err != nil {
			t.Fatal(err)
		}
	}
	return a, out
}

// pick is the number key of a menu item, wherever it is on this system.
func pick(a *App, key string) string {
	items := a.homeItems(a.homeState())
	return strconv.Itoa(slices.IndexFunc(items, func(i homeItem) bool { return i.key == key }) + 1)
}

func TestPlainPrivatizeWithoutTerminalShowsHelp(t *testing.T) {
	a, out, _ := newApp(t, "")
	if code := a.Run(nil); code != 0 {
		t.Fatal(code)
	}
	if s := out.String(); !strings.Contains(s, "Usage: privatize <command>") || !strings.Contains(s, "on its own for a menu") {
		t.Fatalf("not the help:\n%s", s)
	}
}

func TestHomeWelcomeOnce(t *testing.T) {
	a, out := homeApp(t, "3q", false) // 3: Skip for now, then quit
	if code := a.Run(nil); code != 0 {
		t.Fatal(code)
	}
	s := out.String()
	for _, want := range []string{"Welcome to Privatize", "Use Pro from the app", "Skip for now", "Free", "Blocking is off", "Turn blocking on", "Who is this?", "Sign in"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if c, _ := config.Load(); !c.Welcomed {
		t.Error("the welcome wasn't remembered")
	}
	a.keys, a.In = nil, strings.NewReader("q")
	out.b.Reset()
	a.Run(nil)
	if s := out.String(); strings.Contains(s, "Welcome") || !strings.Contains(s, "Turn blocking on") {
		t.Errorf("second time:\n%s", s)
	}
	if strings.Contains(strings.ToLower(s), "tracker") || strings.Contains(s, "talks to") {
		t.Error("wording")
	}
}

func TestHomeWho(t *testing.T) {
	a, out := homeApp(t, "", true)
	a.In = strings.NewReader(pick(a, "who") + "graph.facebook.com\n\rq")
	if code := a.Run(nil); code != 0 {
		t.Fatal(code)
	}
	if s := out.String(); !strings.Contains(s, "Meta") || !strings.Contains(s, "Press Enter for the menu") {
		t.Errorf("who from the menu:\n%s", s)
	}
}

func TestHomeArrowKeys(t *testing.T) {
	a, _ := homeApp(t, "", true)
	items := a.homeItems(a.homeState())
	a.In = strings.NewReader("\x1b[B\x1b[B\x1b[A\x1b[B\r")
	if got := a.menu(nil, items); got != items[2].key {
		t.Errorf("down, down, up, down picked %q, want %q", got, items[2].key)
	}
	for _, k := range []string{"q", "\x1b", "\x03", ""} {
		a.keys, a.In = nil, strings.NewReader(k)
		if got := a.menu(nil, items); got != "quit" {
			t.Errorf("%q: %q", k, got)
		}
	}
}

func TestHomeBlockingAsksForAnAdministrator(t *testing.T) {
	a, out := homeApp(t, "", true)
	var asked []string
	a.Elevate = func(args []string) (int, bool) { asked = args; return a.Run(append(args, "--core")), true }
	lives := 0
	a.OpenLive = func() int { lives++; return 0 }
	a.In = strings.NewReader(pick(a, "block") + "\rq")
	if code := a.Run(nil); code != 0 {
		t.Fatal(code)
	}
	if want := []string{"block", "on", "--hosts", a.HostsFile}; !slices.Equal(asked, want) {
		t.Fatalf("ran %q, want %q", asked, want)
	}
	if s := out.String(); !strings.Contains(s, "Now blocking") || !strings.Contains(s, "Blocking is on · ") || !strings.Contains(s, "Turn blocking off") || strings.Contains(s, "Opening live") != liveSupported {
		t.Errorf("after turning it on:\n%s", s)
	}
	a.keys, a.In = nil, strings.NewReader(pick(a, "block")+"\rq")
	a.Run(nil)
	if asked[1] != "off" {
		t.Errorf("second time ran %q", asked)
	}
	if want := map[bool]int{true: 1, false: 0}[liveSupported]; lives != want {
		t.Errorf("live opened %d times; want %d (once after turning blocking on, where live works)", lives, want)
	}
	if b, _ := os.ReadFile(a.HostsFile); string(b) != "127.0.0.1 localhost\n" {
		t.Errorf("hosts file not back:\n%s", b)
	}
}

func TestHomeByNumberWithoutRawKeys(t *testing.T) {
	a, out := homeApp(t, "", true)
	a.Raw = func() (func(), error) { return nil, errors.New("no") }
	a.In = strings.NewReader("99\n" + pick(a, "help") + "\n\nq\n")
	if code := a.Run(nil); code != 0 {
		t.Fatal(code)
	}
	if s := out.String(); !strings.Contains(s, "Type a number") || !strings.Contains(s, "Usage: privatize") {
		t.Errorf("by number:\n%s", s)
	}
}
