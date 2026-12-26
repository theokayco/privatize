package cli

import (
	"encoding/json"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/logs"
)

// Records the demo for the web page: LIVE_FRAMES=<folder> go test ./internal/cli -run TestRecordLive
// Each frame holds only the lines that changed since the one before.
func TestRecordLive(t *testing.T) {
	dir := os.Getenv("LIVE_FRAMES")
	if dir == "" {
		t.Skip("set LIVE_FRAMES to record")
	}
	const fps, warm, length = 10, 38, 30 // seconds
	// blocked is the narrow one with blocking on; deck is the screen-only panel, with blocking off and on.
	for name, size := range map[string][2]int{"wide": {106, 30}, "narrow": {58, 27}, "blocked": {58, 27}, "deck": {64, 20}, "deck-blocked": {64, 20}} {
		v := testView(t, true)
		block := strings.HasSuffix(name, "blocked")
		if block {
			v.here, v.blocking = true, true
		}
		v.label = "Demo, made-up traffic"
		r := rand.New(rand.NewSource(11))
		next, visit := liveStart, []string{}
		keys := map[int]string{12 * fps: "down", 12*fps + 6: "down", 13*fps + 2: "down", 20 * fps: "esc"}
		var frames []map[int]string
		var prev []string
		for f := -warm * fps; f < length*fps; f++ {
			now := liveStart.Add(time.Duration(f+warm*fps) * time.Second / fps)
			for !next.After(now) {
				if len(visit) == 0 {
					visit = demoVisits[r.Intn(len(demoVisits))]
					next = next.Add(time.Duration(500+r.Intn(1800)) * time.Millisecond)
					continue
				}
				v.add(logs.Event{Time: next, Host: visit[0], Blocked: block && v.resolve(visit[0]).Kind == "data_collector"}, next)
				visit = visit[1:]
				next = next.Add(time.Duration(40+r.Intn(260)) * time.Millisecond)
			}
			v.step(now)
			if f < 0 {
				continue
			}
			if k := keys[f]; k != "" {
				v.key(k)
			}
			lines := v.frame(size[0], size[1], now)
			diff := map[int]string{}
			for i, l := range lines {
				if i >= len(prev) || prev[i] != l {
					diff[i] = l
				}
			}
			frames, prev = append(frames, diff), lines
		}
		// picks: the last screen with each company looked at in turn, for the knob and the touch screen on the page.
		now := liveStart.Add((warm + length) * time.Second)
		var picks []map[int]string
		for i := 0; i < len(v.ranking()); i++ {
			v.key("down")
			lines, diff, seen := v.frame(size[0], size[1], now), map[int]string{}, false
			for i, l := range lines {
				seen = seen || strings.HasPrefix(strings.TrimSpace(plainText(l)), "›")
				if prev[i] != l {
					diff[i] = l
				}
			}
			if !seen {
				break
			}
			picks = append(picks, diff)
		}
		b, _ := json.Marshal(map[string]any{"cols": size[0], "rows": size[1], "fps": fps, "frames": frames, "picks": picks})
		if err := os.WriteFile(filepath.Join(dir, "live-"+name+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

var colourCodes = regexp.MustCompile("\x1b\\[[0-9;]*m")

func plainText(s string) string { return colourCodes.ReplaceAllString(s, "") }

// Records the menu opening for the web page, with blocking off and on, as Apple's Terminal shows it. The page has the
// same font (net/assets/art.ttf). The traffic is made up.
// LIVE_FRAMES=<folder> LIVE_VERSION=<version> go test ./internal/cli -run TestRecordMenu
func TestRecordMenu(t *testing.T) {
	dir := os.Getenv("LIVE_FRAMES")
	if dir == "" {
		t.Skip("set LIVE_FRAMES to record")
	}
	old := Version
	Version = os.Getenv("LIVE_VERSION")
	defer func() { Version = old }()
	t.Setenv("COLORTERM", "truecolor")
	a, _ := homeApp(t, "", true)
	a.art = true
	a.Now = func() time.Time { return liveStart }
	hours := []int64{9, 3, 1, 0, 0, 2, 31, 74, 118, 96, 142, 87, 131, 164, 120, 98, 155, 109, 61, 40, 22, 18, 12, 6}[:liveStart.Hour()+1]
	var sum int64
	for _, h := range hours {
		sum += h
	}
	hours = append(hours, make([]int64, 24-len(hours))...)
	on := homeState{plan: "Free", blocking: true, names: 167303, since: liveStart.Add(-134 * time.Minute).Unix(),
		stats: &filter.Status{Blocked: sum, Lookups: sum*3 + 211, Rules: 167303, Hours: hours}}
	const fps, seconds = 10, 5
	back := regexp.MustCompile("48;2;([0-9]+;[0-9]+;[0-9]+)")
	for name, size := range map[string][2]int{"menu": {78, 32}, "menu-on": {78, 32}, "menu-deck": {78, 25}, "menu-deck-on": {78, 25}} {
		st := homeState{plan: "Free"}
		if strings.HasSuffix(name, "-on") {
			st = on
		}
		items, f := a.homeItems(st), a.facts(st)
		draw := func(sel int, at float64) []string {
			if f.watching = st.stats != nil; f.watching {
				f.live = nil
				for i, h := range []string{"graph.facebook.com", "doubleclick.net", "app-measurement.com", "ads.tiktok.com", "api.mixpanel.com", "static.criteo.net"} {
					f.live = append(f.live, liveLine{liveStart.Add(time.Duration(-2-3*i) * time.Second), h})
				}
			}
			lines := a.drawScreen(size[0], size[1], st, f, items, sel, min(1, at/.45), -2.2+math.Floor(at*5)/5*.7).lines()
			for i, l := range lines {
				lines[i] = regexp.MustCompile("\x1b\\[[0-9]+G").ReplaceAllString(l, "")
			}
			return lines
		}
		changed := func(was, is []string) map[int]string {
			diff := map[int]string{}
			for i, l := range is {
				if was == nil || was[i] != l {
					diff[i] = l
				}
			}
			return diff
		}
		var frames, picks []map[int]string
		var prev []string
		for i := range fps * seconds {
			lines := draw(0, float64(i+1)/fps)
			frames, prev = append(frames, changed(prev, lines)), lines
		}
		// picks is the last screen with each item chosen in turn, and items where each one is, for the knob and a finger.
		type spot struct {
			Name string `json:"name"`
			Row  int    `json:"row"`
		}
		var spots []spot
		for i, it := range items {
			lines := draw(i, seconds)
			picks = append(picks, changed(prev, lines))
			row := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(plainText(l), it.label) })
			if row < 0 {
				t.Fatalf("%s: no %q", name, it.label)
			}
			spots = append(spots, spot{it.label, row})
		}
		var edge []string // the colours at the top and the bottom, to fill the glass around it
		for _, l := range []string{prev[0], prev[len(prev)-1]} {
			edge = append(edge, "rgb("+strings.ReplaceAll(back.FindStringSubmatch(l)[1], ";", ",")+")")
		}
		b, _ := json.Marshal(map[string]any{"cols": size[0], "rows": size[1], "fps": fps, "frames": frames, "picks": picks, "items": spots, "back": edge})
		if err := os.WriteFile(filepath.Join(dir, name+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
