package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/filter"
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
	a, _ := homeApp(t, "")
	now := time.Date(2026, 12, 25, 16, 30, 0, 0, time.Local)
	a.Now = func() time.Time { return now }
	states := map[string]homeState{"on": {plan: "Free", blocking: true, names: 40244}, "off": {plan: "Free"}, "app": {plan: "Free", blocking: true, app: true},
		"pro": {plan: "Pro", pro: true, key: "k", blocking: true, app: true}, "out": {plan: "Disconnected"}, "first": {plan: "Free", blocking: true, app: true}, "counts": sampleState()}
	first := []homeItem{{"link", "Use Pro from the app", "Link it with your phone, no account"}, {"email", "Sign in with email", "Your Pro on this computer"}, {"back", "Back", ""}}
	feed, open := sampleFeed(t, now, true), sampleFeed(t, now, false)
	shared := a
	var wg sync.WaitGroup
	for _, art := range []bool{false, true} {
		for name, st := range states {
			wg.Add(1)
			go func() {
				defer wg.Done()
				b := *shared // each its own, and at the same time: there are many
				a, fail := &b, t.Errorf
				a.art = art
				items := a.homeItems(st)
				f := a.facts(st)
				switch name {
				case "first":
					items = first
				case "on", "pro":
					f.feed = feed
				case "off":
					f.feed = open
				case "app":
					f.hint = "Start counting (asks for your password once)"
				}
				for _, size := range [][2]int{{64, 21}, {78, 24}, {80, 24}, {95, 40}, {96, 21}, {96, 28}, {100, 30}, {120, 30}, {104, 31}, {104, 33}, {122, 36}, {150, 44}, {240, 70}} {
					sides := map[string]bool{}
					for sel := range items {
						for _, p := range panes(items[sel].key) {
							f.pane, f.spin = p, sel*5
							c := a.drawScreen(size[0], size[1], st, f, items, sel, 1, 0)
							rows := plainRows(c)
							s := strings.Join(rows, "\n")
							if name == "app" && size[0] >= wideW && items[sel].key == "live" && !strings.Contains(s, "Start counting") {
								fail("%v: how to start counting isn't on the screen\n%s", size, s)
							}
							for _, it := range items {
								if !strings.Contains(s, it.label) {
									fail("%s %v: %q isn't on the screen\n%s", name, size, it.label, s)
								}
							}
							if st.app && size[0] >= 90 && !strings.Contains(s, "in the Privatize app") || !strings.Contains(s, "v"+Version+" ") {
								fail("%s %v: status\n%s", name, size, s)
							}
							if low := strings.ToLower(s); strings.Contains(low, "tracker") || strings.Contains(low, "talks to") {
								fail("wording")
							}
							if !strings.Contains(s, seen(nameDots[1])) && !strings.Contains(s, artTable["name"][0]) {
								fail("%s %v: no name\n%s", name, size, s)
							}
							framed := false
							for y, l := range rows { // nothing written runs over a frame's right edge
								l = strings.TrimSpace(l)
								if strings.HasPrefix(l, "╭") {
									framed = true
								}
								if framed && !strings.HasSuffix(l, "│") && !strings.HasSuffix(l, "╮") && !strings.HasSuffix(l, "╯") {
									fail("%s %v %s: row %d runs over\n%s", name, size, items[sel].key, y, s)
								}
								if strings.HasPrefix(l, "╰") {
									framed = false
								}
							}
							if framed || !strings.Contains(s, "Choose") && !strings.Contains(s, "Select") || strings.Count(s, "╭") != strings.Count(s, "╰") {
								fail("%s %v %s: cut off\n%s", name, size, items[sel].key, s)
							}
							for y, l := range c.lines() {
								if visibleLen(l) != size[0] {
									fail("%s %v: row %d is %d wide", name, size, y, visibleLen(l))
								}
							}
							if size[0] >= wideW && !p.open && size[1] >= 28 {
								side := ""
								for _, l := range rows {
									if r := []rune(l); len(r) > size[0]/2 {
										side += string(r[size[0]/2:]) + "\n"
									}
								}
								if sides[side] && items[sel].key != "back" {
									fail("%s %v: %s shows the same as another item\n%s", name, size, items[sel].key, s)
								}
								sides[side] = true
							}
						}
					}
				}
			}()
		}
	}
	wg.Wait()
	if dir := os.Getenv("SCREEN_OUT"); dir != "" {
		for name, st := range states {
			f := a.facts(st)
			items := a.homeItems(st)
			if name == "first" {
				items = first
			} else if name == "on" || name == "pro" {
				f.feed = feed
			} else if name == "off" {
				f.feed = open
			} else if name == "app" {
				f.hint = "Start counting (asks for your password once)"
			}
			for _, size := range [][2]int{{80, 24}, {120, 30}} {
				for sel, it := range items {
					for i, p := range panes(it.key) {
						for _, a.art = range []bool{false, true} {
							f.pane = p
							c := a.drawScreen(size[0], size[1], st, f, items, sel, 1, -2.2)
							out := filepath.Join(dir, fmt.Sprintf("scr-%s-%s%d-%d%s.ans", name, it.key, i, size[0], map[bool]string{true: "-art"}[a.art]))
							if err := os.WriteFile(out, []byte(strings.Join(c.lines(), "\r\n")), 0o644); err != nil {
								t.Fatal(err)
							}
						}
					}
				}
			}
		}
	}
}

// panes are the ways an item's right side can be: looked at, and in use.
func panes(key string) []pane {
	out := []pane{{sel: -1}}
	add := func(p pane) { p.open, p.key = true, key; out = append(out, p) }
	switch key {
	case "who":
		add(pane{sel: 0})
		for _, q := range []string{"facebook.com", "graph.facebook.com", "google", "meta", "Goo", "zzzz", "example.org", "https://a-very-long-address.with-many-parts.example.com/and/a/path?that=goes&on=and&on"} {
			add(pane{sel: -1, typed: q})
		}
	case "check":
		add(pane{sel: 0})
		add(pane{sel: -1, typed: "https://example.com/login", rows: say(60, badRow, "This link is on a scam list. Don't open it.")})
		add(pane{sel: -1, typed: "x.example", busy: true})
	case "allow":
		add(pane{sel: 2})
		add(pane{sel: 1, site: "a-long-name-for-a-site.somewhere.example.com"})
	case "plan":
		add(pane{sel: 1})
	case "help":
		add(pane{sel: 12})
		add(pane{sel: -1, about: "block", rows: say(60, plainRow, strings.Repeat("  privatize block on\n", 30))})
	}
	return out
}

// sampleFeed is a day of made-up lookups, counted as the counter does and carried on from.
func sampleFeed(t *testing.T, now time.Time, blocking bool) *liveView {
	t.Helper()
	ix, _, err := data.Index()
	if err != nil {
		t.Fatal(err)
	}
	at := now.Add(-40 * time.Hour)
	c := newTally(ix, func() time.Time { return at })
	if blocking {
		c.setBlocking(40244)
	}
	hosts := []string{"graph.facebook.com", "doubleclick.net", "graph.facebook.com", "ssl.google-analytics.com", "app-measurement.com", "graph.facebook.com", "ads.tiktok.com", "doubleclick.net", "criteo.com", "www.apple.com", "example.com"}
	for i := 0; at.Before(now); i++ {
		if h := at.Hour(); h > 6 || i%5 == 0 {
			host := hosts[(i*i/7+i)%len(hosts)]
			c.See(filter.Event{Kind: "q", Name: host, Time: at.UnixMilli(), Blocked: blocking && ix.Resolve(host).DataCollector})
		}
		at = at.Add(time.Duration(9+i%23+30*(i/400%2)) * time.Second)
	}
	at = now
	var today counted
	if err := json.Unmarshal(c.Today(), &today); err != nil {
		t.Fatal(err)
	}
	v := newLiveView(ix, "This Mac", "", true, now)
	v.here = true
	v.setBlocking(blocking, 40244, nil)
	v.carryOn(today)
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
	if !liveSupported {
		t.Skip("the full screen is where live is")
	}
	a, out := homeApp(t, "\x1b[B\x1b[B\x1b[A\r")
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

// The right side: type, pick, go back, leave for what needs the terminal.
func TestPane(t *testing.T) {
	a, _ := homeApp(t, "")
	a.Color, a.Width, a.Height = true, 122, 36
	st := homeState{plan: "Free", blocking: true}
	items := a.homeItems(st)
	item := func(key string) string {
		for i, it := range items {
			if it.key == key {
				return strconv.Itoa(i + 1)
			}
		}
		t.Fatal(key)
		return ""
	}
	run := func(keys string) string {
		a.keys, a.In, a.homeSel = nil, strings.NewReader(keys), ""
		got, ok := a.screenMenu(st, items)
		if !ok {
			t.Fatal("no screen")
		}
		return got
	}
	for keys, want := range map[string]string{
		item("plan") + "\r":                   "link",
		item("plan") + "\x1b[B\r":             "email",
		item("check") + "\r":                  "link", // it comes with Pro
		item("plan") + "\x1bq":                "quit",
		item("who") + "qk1\x7f\x1b\x1b" + "1": items[0].key, // letters are typed, not commands; esc clears, then goes back
		item("help") + "\r\x1b\x1b" + "1":     items[0].key,
		item("who") + "\x03":                  "quit",
	} {
		if got := run(keys); got != want {
			t.Errorf("%q gave %q, not %q", keys, got, want)
		}
	}
	f := a.facts(st)
	f.pane = a.openPane("who", st)
	press := func(k string) {
		if got := a.paneKey(k, st, &f, a.side("who", st, f, 60), 60, nil); got != "" {
			t.Fatalf("%q left the screen: %q", k, got)
		}
	}
	for _, k := range typedKeys("Facebook.com") {
		press(k)
	}
	if s := a.side("who", st, f, 60); f.pane.typed != "Facebook.com" || !strings.Contains(fmt.Sprint(s.rows), "graph.facebook.com") {
		t.Fatalf("%q: %v", f.pane.typed, s.rows)
	}
	f.pane.typed = "google"
	press("down")
	press("enter")
	if s := a.side("who", st, f, 60); f.pane.typed == "google" || s.low != "The company" {
		t.Fatalf("picking gave %q, %q", f.pane.typed, s.low)
	}
}

func TestTypedKeys(t *testing.T) {
	got := strings.Join(typedKeys("Aé\x1b[A\x1b[1;5B\x1b[C\r\x1b"), ",")
	if got != "A,é,up,down,enter,esc" {
		t.Fatal(got)
	}
}
