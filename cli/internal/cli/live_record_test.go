package cli

import (
	"encoding/json"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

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
	// blocked is the narrow one with blocking on; deck is the small screen in the page's commands section.
	for name, size := range map[string][2]int{"wide": {106, 30}, "narrow": {58, 27}, "blocked": {58, 27}, "deck": {64, 20}} {
		v := testView(t, true)
		block := name == "blocked"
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
		b, _ := json.Marshal(map[string]any{"cols": size[0], "rows": size[1], "fps": fps, "frames": frames})
		if err := os.WriteFile(filepath.Join(dir, "live-"+name+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// screen keeps the lines a terminal would show, for the few codes the menu uses.
type screen struct {
	mu    sync.Mutex
	lines []string
	row   int
}

var screenCodes = regexp.MustCompile("\x1b\\[([0-9]*)([AK])|\x1b\\[\\?25[lh]|[\r\n]|\x1b\\[[0-9;]*m|[^\r\n\x1b]+")

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range screenCodes.FindAllStringSubmatch(string(p), -1) {
		for len(s.lines) <= s.row {
			s.lines = append(s.lines, "")
		}
		switch {
		case m[2] == "A":
			n, _ := strconv.Atoi(m[1])
			s.row -= n
		case m[2] == "K":
			s.lines[s.row] = ""
		case m[0] == "\n":
			s.row++
		case m[0] == "\r" || strings.HasPrefix(m[0], "\x1b[?"):
		default:
			s.lines[s.row] += m[0]
		}
	}
	return len(p), nil
}

func (s *screen) shown() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.lines...)
}

// Records the menu opening for the web page, with blocking off and on:
// LIVE_FRAMES=<folder> LIVE_VERSION=<version> go test ./internal/cli -run TestRecordMenu
func TestRecordMenu(t *testing.T) {
	dir := os.Getenv("LIVE_FRAMES")
	if dir == "" {
		t.Skip("set LIVE_FRAMES to record")
	}
	old := Version
	Version = os.Getenv("LIVE_VERSION")
	defer func() { Version = old }()
	t.Setenv("CI", "")
	const fps, seconds, cols = 20, 3, 68 // 68 columns is the narrowest with the whole wordmark
	for name, st := range map[string]homeState{"menu": {plan: "Free"}, "menu-on": {plan: "Free", blocking: true, names: 167303}} {
		a, _, _ := newApp(t, "")
		in, hold := io.Pipe()
		scr := &screen{}
		a.Out, a.In, a.Color, a.OutIsTTY, a.InIsTTY, a.Width = scr, in, true, true, true, cols
		a.Raw = func() (func(), error) { return func() {}, nil }
		done := make(chan struct{})
		go func() { a.menu(a.homeHeader(st), a.homeItems(st)); close(done) }()
		var frames []map[int]string
		var prev []string
		tick := time.NewTicker(time.Second / fps)
		for len(frames) < fps*seconds {
			<-tick.C
			diff := map[int]string{}
			lines := scr.shown()
			for i, l := range lines {
				if i >= len(prev) || prev[i] != l {
					diff[i] = l
				}
			}
			frames, prev = append(frames, diff), lines
		}
		tick.Stop()
		hold.Close()
		<-done
		b, _ := json.Marshal(map[string]any{"cols": cols, "rows": len(prev), "fps": fps, "frames": frames})
		if err := os.WriteFile(filepath.Join(dir, name+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
