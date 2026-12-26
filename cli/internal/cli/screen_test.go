package cli

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/logs"
)

func plainRows(c *canvas) []string {
	var out []string
	for y := 0; y < c.h; y++ {
		var b strings.Builder
		for x := 0; x < c.w; x++ {
			b.WriteRune(c.at(x, y).r)
		}
		out = append(out, b.String())
	}
	return out
}

// seen is a row of dots as it lands on the screen, where an empty cell is a space.
func seen(s string) string { return strings.Trim(strings.ReplaceAll(s, "\u2800", " "), " ") }

func sampleState() homeState {
	h := []int64{12, 4, 2, 1, 0, 3, 40, 160, 420, 610, 480, 390, 700, 820, 610, 540, 760, 0, 0, 0, 0, 0, 0, 0}
	return homeState{plan: "Free", blocking: true, names: 40244, since: 1000, stats: &filter.Status{Blocked: 5552, Lookups: 31870, Rules: 40244, Hours: h}}
}

// Every item, state and window size draws without writing outside the frames, and says only what's known.
func TestScreen(t *testing.T) {
	t.Setenv("COLORTERM", "truecolor")
	a, _ := homeApp(t, "", true)
	a.Now = func() time.Time { return time.Date(2026, 12, 25, 16, 30, 0, 0, time.Local) }
	on := sampleState()
	on.since = a.Now().Add(-134 * time.Minute).Unix()
	states := map[string]homeState{"on": on, "off": {plan: "Free"}, "app": {plan: "Free", blocking: true, app: true}, "pro": {plan: "Pro", pro: true, key: "k", blocking: true, app: true}, "out": {plan: "Disconnected"}, "first": {plan: "Free", blocking: true, app: true}}
	for _, art := range []bool{false, true} {
		a.art = art
		for name, st := range states {
			items := a.homeItems(st)
			f := a.facts(st)
			if name == "first" { // the choices on the first run, with the longest names
				items = []homeItem{{"link", "Use Pro from the app", "Link it with your phone, no account"}, {"email", "Sign in with email", "Your Pro on this computer"}, {"skip", "Skip for now", "Sign in later from the menu"}}
			}
			if name == "pro" {
				f.feed = sampleFeed(t, a.Now())
			} else if name == "app" {
				f.hint = "Show live numbers (needs your password)"
			}
			for _, size := range [][2]int{{64, 21}, {80, 24}, {95, 40}, {96, 21}, {96, 28}, {100, 30}, {120, 30}, {104, 31}, {104, 33}, {122, 36}, {150, 44}, {240, 70}} {
				for sel := range items {
					c := a.drawScreen(size[0], size[1], st, f, items, sel, 1, 0)
					rows := plainRows(c)
					s := strings.Join(rows, "\n")
					for _, it := range items {
						if !strings.Contains(s, it.label) {
							t.Fatalf("%s %v: %q isn't on the screen\n%s", name, size, it.label, s)
						}
					}
					if st.app && size[0] >= 90 && !strings.Contains(s, "in the Privatize app") || !strings.Contains(s, "v"+Version+" ") {
						t.Fatalf("%s %v: status\n%s", name, size, s)
					}
					if low := strings.ToLower(s); strings.Contains(low, "tracker") || strings.Contains(low, "talks to") {
						t.Fatal("wording")
					}
					if !strings.Contains(s, "Quit") || strings.Contains(strings.ToLower(s), "blocked today") != (name == "on") || !strings.Contains(s, seen(nameDots[1])) && !strings.Contains(s, artTable["name"][0]) || !hasNumber(s, f, a.Now()) {
						t.Fatalf("%s %v\n%s", name, size, s)
					}
					framed := false
					for y, l := range rows { // nothing written runs over a frame's right edge
						l = strings.TrimSpace(l)
						if strings.HasPrefix(l, "╭") {
							framed = true
						}
						if framed && !strings.HasSuffix(l, "│") && !strings.HasSuffix(l, "╮") && !strings.HasSuffix(l, "╯") {
							t.Fatalf("%s %v: row %d runs over\n%s", name, size, y, s)
						}
						if strings.HasPrefix(l, "╰") {
							framed = false
						}
					}
					if framed || !strings.Contains(s, "Choose") && !strings.Contains(s, "Select") || strings.Count(s, "╭") != strings.Count(s, "╰") {
						t.Fatalf("%s %v: cut off\n%s", name, size, s)
					}
					for y, l := range c.lines() {
						if visibleLen(l) != size[0] {
							t.Fatalf("%s %v: row %d is %d wide", name, size, y, visibleLen(l))
						}
					}
				}
			}
		}
	}
	if dir := os.Getenv("SCREEN_OUT"); dir != "" {
		for name, st := range map[string]homeState{"on": on, "app": states["app"], "watch": states["app"], "off": states["off"]} {
			items := a.homeItems(st)
			for _, size := range [][2]int{{80, 24}, {100, 30}, {120, 30}, {122, 38}} {
				f := a.facts(st)
				if f.watching = name == "on"; f.watching {
					at := time.Date(2026, 12, 25, 16, 42, 21, 0, time.Local)
					for i, n := range []string{"graph.facebook.com", "doubleclick.net", "ssl.google-analytics.com", "app-measurement.com"} {
						f.live = append(f.live, liveLine{at.Add(-time.Duration(3*i) * time.Second), n})
					}
				}
				if name == "app" {
					f.hint = "Show live numbers (needs your password)"
				} else if name == "watch" {
					f.feed = sampleFeed(t, a.Now())
				}
				for _, a.art = range []bool{false, true} {
					c := a.drawScreen(size[0], size[1], st, f, items, 0, 1, -2.2)
					p := filepath.Join(dir, fmt.Sprintf("scr-%s-%d%s.ans", name, size[0], map[bool]string{true: "-art"}[a.art]))
					if err := os.WriteFile(p, []byte(strings.Join(c.lines(), "\r\n")), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
}

// hasNumber says whether the big number is on the screen, in type, dots or artwork.
func hasNumber(s string, f screenFacts, now time.Time) bool {
	big := f.watched(now).big
	return strings.Contains(s, big) || strings.Contains(s, seen(digitDots[rune(big[0])][1])) || strings.Contains(s, strings.TrimSpace(artTable[big[:1]][1]))
}

// sampleFeed is two minutes of made-up lookups, as the menu sees them with the Privatize app blocking.
func sampleFeed(t *testing.T, now time.Time) *liveView {
	t.Helper()
	ix, _, err := data.Index()
	if err != nil {
		t.Fatal(err)
	}
	v := newLiveView(ix, "This Mac", "", true, now.Add(-134*time.Second))
	v.here = true
	v.setBlocking(true, 40244, nil)
	v.appMatch = func(h string) bool { return ix.Resolve(h).DataCollector }
	hosts := []string{"graph.facebook.com", "doubleclick.net", "ssl.google-analytics.com", "app-measurement.com", "ads.tiktok.com", "criteo.com", "www.apple.com"}
	for i := range 1340 {
		at := now.Add(time.Duration(i-1340) * 100 * time.Millisecond)
		if wave := 5 + 4*math.Sin(float64(i)/40)*math.Sin(float64(i)/97); float64(i*7%11) < wave {
			v.add(logs.Event{Time: at, Host: hosts[i%len(hosts)], Client: strconv.Itoa(i)}, at)
		}
	}
	return v
}

func TestArt(t *testing.T) {
	dir := t.TempDir()
	for _, want := range []bool{true, false} {
		if fresh, err := putArt(dir); err != nil || fresh != want {
			t.Fatalf("fresh %v, %v", fresh, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, artFile), []byte("an older one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if fresh, err := putArt(dir); err != nil || !fresh {
		t.Fatal("an older font stayed", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Fatal("files left behind", left)
	}
	for key := range itemMarks {
		if artTable["i-"+key] == nil {
			t.Errorf("no icon for %s", key)
		}
	}
	for _, m := range tileMarks {
		if artTable["i-"+m] == nil {
			t.Errorf("no icon %s", m)
		}
	}
}

func TestOnTheList(t *testing.T) {
	ix, _, err := data.Index()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range onTheList {
		if got := ix.Resolve(k[0]); !got.DataCollector || got.Company == nil || got.Company.Name != k[1] {
			t.Errorf("%s: %+v", k[0], got)
		}
	}
}

func TestScreenKeys(t *testing.T) {
	a, out := homeApp(t, "\x1b[B\x1b[B\x1b[A\r", true)
	a.Color, a.Width, a.Height = true, 122, 36
	st := homeState{plan: "Free"}
	items := a.homeItems(st)
	got, ok := a.screenMenu(st, items)
	if !ok || got != items[1].key {
		t.Fatalf("down, down, up chose %q %v", got, ok)
	}
	if s := out.String(); !strings.HasPrefix(s, "\x1b[?1049h") || !strings.HasSuffix(s, "\x1b[?25h\x1b[?1049l") {
		t.Error("the terminal wasn't put back")
	}
	for _, k := range []string{"q", "\x1b", "\x03", ""} {
		a.keys, a.In = nil, strings.NewReader(k)
		if got, _ := a.screenMenu(st, items); got != "quit" {
			t.Errorf("%q: %q", k, got)
		}
	}
	a.Height = 36
	t.Setenv("TERM", "linux")
	if _, ok := a.screenMenu(st, items); ok {
		t.Error("a plain console got the screen")
	}
	t.Setenv("TERM", "xterm-256color")
	a.Height = 15
	if _, ok := a.screenMenu(st, items); ok {
		t.Error("too small a window got the screen")
	}
}

func TestLiveLines(t *testing.T) {
	var f screenFacts
	for i, e := range []filter.Event{{Kind: "q", Name: "a.example", Blocked: true}, {Kind: "q", Name: "a.example", Blocked: true},
		{Kind: "q", Name: "open.example"}, {Kind: "added", Name: "b.example", Blocked: true}, {Kind: "q", Name: "x" + filter.CheckSuffix, Blocked: true},
		{Kind: "q", Name: "c.example", Blocked: true}} {
		e.Time = int64(1000 * i)
		f.saw(e)
	}
	if len(f.live) != 2 || f.live[0].name != "c.example" || f.live[1].name != "a.example" {
		t.Fatalf("%+v", f.live)
	}
	for i := range 50 {
		f.saw(filter.Event{Kind: "q", Name: fmt.Sprint(i), Blocked: true})
	}
	if len(f.live) != 8 || f.live[0].name != "49" {
		t.Fatalf("%+v", f.live)
	}
}
