//go:build darwin || linux

package filter

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type testTally struct {
	mu    sync.Mutex
	n     int64
	saved int
}

func (t *testTally) See(Event) { t.mu.Lock(); t.n++; t.mu.Unlock() }
func (t *testTally) Today() json.RawMessage {
	t.mu.Lock()
	defer t.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"day": "x", "blocked": t.n})
	return b
}
func (t *testTally) Counts() (int64, int64, int64, []int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.n, t.n, 0, make([]int64, 24)
}
func (t *testTally) Save(string) { t.mu.Lock(); t.saved++; t.mu.Unlock() }

// The counter counts with nobody looking, starts watching again when that ends, and hands over what it has.
func TestRunCounter(t *testing.T) {
	dir, err := os.MkdirTemp("", "pvc") // a short path: a socket's can't be long
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	oldDir, oldSocket := counterDir, counterSocket
	counterDir, counterSocket = dir, filepath.Join(dir, "c.sock")
	defer func() { counterDir, counterSocket = oldDir, oldSocket }()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tally := &testTally{}
	runs := 0
	o := CounterOptions{Version: "t", Tally: tally, Load: func(string) {}, Blocking: func() int { return 5 },
		Watch: func(ctx context.Context, see func(Event)) error {
			runs++
			see(Event{Kind: "q", Name: "a.example", Blocked: true})
			if runs == 1 {
				return errors.New("it stopped")
			}
			for ctx.Err() == nil {
				see(Event{Kind: "q", Name: "b.example", Blocked: true})
				time.Sleep(20 * time.Millisecond)
			}
			return nil
		}}
	if err := RunCounter(ctx, o); err != nil { // not turned on: nothing happens
		t.Fatal(err)
	}
	if _, ok := CounterStatus(time.Now()); ok || runs != 0 {
		t.Fatal("it ran while off")
	}
	if err := os.WriteFile(counterStatePath(), []byte(`{"version":"t","on":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- RunCounter(ctx, o) }()
	time.Sleep(1500 * time.Millisecond) // it stopped once by then, and started again a second later
	c, err := DialCounter()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := c.Today(2 * time.Second)
	var got struct{ Blocked int64 }
	if err != nil || json.Unmarshal(raw, &got) != nil || got.Blocked < 5 {
		t.Fatalf("%s %v", raw, err)
	}
	e := <-c.Events
	for e.Kind != "q" {
		e = <-c.Events
	}
	if e.Name != "b.example" || !e.Blocked || e.Time == 0 {
		t.Fatalf("%+v", e)
	}
	c.Close()
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	s, ok := loadStatus(dir)
	if !ok || s.Blocked < got.Blocked || s.Rules != 5 || tally.saved < 2 {
		t.Fatalf("%+v", s)
	}
	if _, err := os.Stat(counterSocket); err == nil {
		t.Error("its socket is still there")
	}
}
