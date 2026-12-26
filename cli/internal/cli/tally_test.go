package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/logs"
)

func testTally(t *testing.T, now *time.Time) *tally {
	t.Helper()
	ix, _, err := data.Index()
	if err != nil {
		t.Fatal(err)
	}
	c := newTally(ix, func() time.Time { return *now })
	c.setBlocking(40000)
	return c
}

func snapshot(t *testing.T, c *tally) counted {
	t.Helper()
	var out counted
	if err := json.Unmarshal(c.Today(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTally(t *testing.T) {
	now := time.Date(2026, 12, 24, 23, 0, 0, 0, time.Local)
	c := testTally(t, &now)
	see := func(name string, blocked bool, aliases ...string) {
		now = now.Add(5 * time.Second)
		c.See(filter.Event{Kind: "q", Name: name, Time: now.UnixMilli(), Blocked: blocked, Aliases: aliases})
	}
	see("graph.facebook.com", true)
	see("graph.facebook.com", true)
	c.See(filter.Event{Kind: "q", Name: "graph.facebook.com", Type: "AAAA", Time: now.UnixMilli(), Blocked: true}) // the same request
	see("doubleclick.net", true)
	see("my-secret-site.example", false)
	see("metrics.my-secret-site.example", false, "x.omtrdc.net")

	l, b, th, hours := c.Counts()
	if l != 5 || b != 3 || th != 1 || hours[23] != 3 {
		t.Fatalf("lookups %d, blocked %d, through %d, hours %v", l, b, th, hours)
	}
	if got := snapshot(t, c); len(got.Recent) == 0 || got.Companies[0].Key != "meta" || got.Companies[0].Blocked != 2 || got.Total.Blocked != 3 {
		t.Fatalf("%+v", got)
	}

	// Saved, it never names a site someone visited, and a restart carries on.
	dir := t.TempDir()
	c.Save(dir)
	file := filepath.Join(dir, filter.TodayFile)
	raw, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(raw), "secret") || !strings.Contains(string(raw), "graph.facebook.com") {
		t.Fatalf("%v: %s", err, raw)
	}
	if fi, _ := os.Stat(file); fi.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Error("others can read it", fi.Mode())
	}
	c = testTally(t, &now)
	c.Load(dir)
	see("graph.facebook.com", true)
	if got := snapshot(t, c); got.Blocked != 4 || got.Total.Blocked != 4 || got.Companies[0].Count != 3 || got.Hours[23] != 4 {
		t.Fatalf("after a restart: %+v", got)
	}

	// A new day starts at zero; the total goes on.
	now = now.Add(2 * time.Hour)
	see("criteo.com", true)
	if got := snapshot(t, c); got.Day != "2026-12-25" || got.Blocked != 1 || got.Total.Blocked != 5 || len(got.Total.Companies) != 4 || got.Hours[1] != 1 {
		t.Fatalf("the next day: %+v", got)
	}
	c.Save(dir)
	now = now.Add(24 * time.Hour)
	c = testTally(t, &now)
	c.Load(dir)
	if got := snapshot(t, c); got.Blocked != 0 || got.Total.Blocked != 5 {
		t.Fatalf("a restart a day later: %+v", got)
	}
}

// Live and the menu start from what's counted, count each lookup once, and agree with the counter afterwards.
func TestCarryOn(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.Local)
	c := testTally(t, &now)
	see := func(name string) filter.Event {
		now = now.Add(3 * time.Second)
		e := filter.Event{Kind: "q", Name: name, Time: now.UnixMilli(), Blocked: true}
		c.See(e)
		return e
	}
	for range 10 {
		see("graph.facebook.com")
	}
	last := see("doubleclick.net")
	v := newLiveView(c.ix, "This Mac", "", false, now)
	v.here = true
	v.setBlocking(true, 40000, nil)
	v.carryOn(snapshot(t, c))
	if v.headline() != 11 || v.shown != 11 || v.inAll().Blocked != 11 {
		t.Fatalf("starts at %d, shown %.0f, %d in all", v.headline(), v.shown, v.inAll().Blocked)
	}
	feed := func(e filter.Event) {
		v.add(logs.Event{Time: time.UnixMilli(e.Time), Host: e.Name, Blocked: true}, now)
	}
	feed(last) // already in the count
	for range 5 {
		feed(see("ads.tiktok.com"))
	}
	want := snapshot(t, c)
	if v.stopped != want.Blocked || v.lookups != want.Lookups || v.inAll().Blocked != want.Total.Blocked || v.hours[12] != want.Hours[12] || want.Blocked != 16 {
		t.Fatalf("live has %d of %d, the counter %+v", v.stopped, v.lookups, want)
	}
	if top := v.today().top(); top[0].Name != "Meta" || top[0].Blocked != 10 || top[1].Name != "TikTok" {
		t.Fatalf("%+v", top)
	}
	lines := strings.Join(v.frame(110, 34, now), "\n")
	if !strings.Contains(lines, "blocked today") || !strings.Contains(lines, "in all, since 25 December") {
		t.Fatal(lines)
	}
	if s := v.goodbye(now); !strings.Contains(s, "Still counting") {
		t.Error(s)
	}
}

// On the menu's colours every row fills the window, with our font or without.
func TestLiveDress(t *testing.T) {
	t.Setenv("COLORTERM", "truecolor")
	now := time.Date(2026, 12, 25, 16, 30, 0, 0, time.Local)
	v := sampleFeed(t, now, true)
	v.panel = true
	for _, v.art = range []bool{false, true} {
		for _, size := range [][2]int{{60, 20}, {80, 24}, {120, 30}, {150, 44}, {40, 10}} {
			lines := v.dress(v.frame(size[0], size[1], now), size[0])
			for i, l := range lines {
				if visibleLen(l) != size[0] {
					t.Fatalf("%v art %v: row %d is %d wide: %q", size, v.art, i, visibleLen(l), plainText(l))
				}
			}
		}
	}
}
