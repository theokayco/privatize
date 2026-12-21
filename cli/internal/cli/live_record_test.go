package cli

import (
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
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
	for name, size := range map[string][2]int{"wide": {106, 30}, "narrow": {58, 27}} {
		v := testView(t, true)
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
				v.add(logs.Event{Time: next, Host: visit[0]}, next)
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
