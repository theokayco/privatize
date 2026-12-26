package filter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"
)

// The counter keeps counting while privatize isn't open: it watches this computer's address lookups, as live does, and
// changes nothing. It's for when something else blocks (the Privatize app) or nothing does; with the filter on, the
// filter counts and the counter rests. Its files and its socket are its own, so turning either on or off leaves the
// other alone.

// CounterOptions is what the running counter needs from the rest of privatize.
type CounterOptions struct {
	Version string
	// Watch reads lookups until ctx ends or it can't.
	Watch func(ctx context.Context, see func(Event)) error
	// Blocking says how many names are blocked now, 0 when nothing blocks. It's asked every few seconds.
	Blocking func() int
	// Load reads today's counts back from dir.
	Load  func(dir string)
	Tally Tally
	Log   io.Writer
}

type counterState struct {
	Version string `json:"version"`
	On      int64  `json:"on"`
}

func counterStatePath() string { return filepath.Join(CounterDir(), stateFile) }

// CounterInstalled says whether the counter is turned on.
func CounterInstalled() bool {
	_, err := os.Stat(counterStatePath())
	return err == nil
}

// CounterStatus is what the counter last said; ok is false when it isn't on or hasn't said anything lately.
func CounterStatus(now time.Time) (Status, bool) {
	if !CounterInstalled() {
		return Status{}, false
	}
	s, ok := loadStatus(CounterDir())
	return s, ok && now.Unix()-s.Updated < 60 && s.Problem == ""
}

// DialCounter connects to the running counter (no password needed for people who can use sudo).
func DialCounter() (*Conn, error) { return dial(CounterSocket()) }

// InstallCounter turns the counter on, or brings it up to date.
func InstallCounter(version, exe string) error {
	if err := os.MkdirAll(CounterDir(), 0o755); err != nil {
		return err
	}
	st := counterState{Version: version, On: time.Now().Unix()}
	if b, err := os.ReadFile(counterStatePath()); err == nil {
		var old counterState
		if json.Unmarshal(b, &old) == nil && old.On > 0 {
			st.On = old.On
		}
	}
	if err := copyBinary(exe, CounterBinary()); err != nil {
		return err
	}
	b, _ := json.Marshal(st)
	if err := writeAtomic(counterStatePath(), b, 0o644); err != nil {
		return err
	}
	began := time.Now().Unix()
	err := installCounterService()
	for range 100 { // it reads its lists first
		if err != nil {
			break
		}
		if s, ok := CounterStatus(time.Now()); ok && s.Started >= began {
			time.Sleep(1500 * time.Millisecond) // long enough to see that it can watch
			if _, ok = CounterStatus(time.Now()); ok {
				return nil
			}
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err == nil {
		err = errors.New("it didn't start")
	}
	why := lastLine(filepath.Join(CounterDir(), "counter.log"))
	RemoveCounter()
	if why != "" {
		err = fmt.Errorf("%w (%s)", err, why)
	}
	return err
}

// RemoveCounter turns the counter off and removes everything it kept.
func RemoveCounter() error {
	if err := removeCounterService(); err != nil {
		return err
	}
	for _, n := range []string{stateFile, stateFile + ".tmp", statusFile, statusFile + ".tmp", TodayFile, TodayFile + ".tmp", "counter.log", filepath.Base(CounterBinary())} {
		os.Remove(filepath.Join(CounterDir(), n))
	}
	os.Remove(CounterSocket())
	os.Remove(CounterDir()) // only if empty
	return nil
}

func lastLine(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	last, line := "", []byte{}
	for _, c := range append(b, '\n') {
		if c != '\n' {
			line = append(line, c)
			continue
		}
		if len(line) > 0 {
			last = string(line)
		}
		line = line[:0]
	}
	return last
}

// RunCounter is the counter itself, as the system runs it: `privatize filter count`. It returns when ctx ends.
func RunCounter(ctx context.Context, o CounterOptions) error {
	logf := func(format string, args ...any) {
		if o.Log != nil {
			fmt.Fprintf(o.Log, time.Now().Format("2006-01-02 15:04:05 ")+format+"\n", args...)
		}
	}
	if !CounterInstalled() {
		logf("not turned on; nothing to do")
		return nil
	}
	os.Remove(CounterSocket())
	ctl, err := net.Listen("unix", CounterSocket())
	if err != nil {
		return fmt.Errorf("control socket: %w", err)
	}
	defer os.Remove(CounterSocket())
	defer ctl.Close()
	os.Chmod(CounterSocket(), 0o660)
	if g := socketGroup(); g >= 0 {
		os.Chown(CounterSocket(), 0, g)
	}
	srv := &Server{Version: o.Version, Tally: o.Tally}
	go serveControl(ctl, srv, func([]string) []string { return nil }, func(string, int64) {})

	filterOn := func() bool { _, on := Active(); return on }
	problem := ""
	started, day, names := time.Now(), time.Now().Format("2006-01-02"), 0
	save := func() {
		s := Status{Version: o.Version, Started: started.Unix(), Updated: time.Now().Unix(), Rules: names, Problem: problem}
		s.Lookups, s.Blocked, s.Through, s.Hours = o.Tally.Counts()
		s.Day = time.Now().Format("2006-01-02")
		if s.Day != day { // whoever is looking starts the new day too
			day = s.Day
			srv.Publish(Event{Kind: "day"})
		}
		saveStatusIn(CounterDir(), s)
		o.Tally.Save(CounterDir())
	}
	stopped := make(chan error, 1)
	var stop context.CancelFunc
	watch := func() {
		o.Load(CounterDir())
		names = o.Blocking()
		var wctx context.Context
		wctx, stop = context.WithCancel(ctx)
		go func() { stopped <- o.Watch(wctx, func(e Event) { srv.Publish(e) }) }()
	}
	if !filterOn() {
		watch()
	}
	save()
	logf("started %s", o.Version)
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	last, wait := time.Now(), time.Second
	var again <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			if stop != nil {
				stop()
				select {
				case <-stopped:
				case <-time.After(3 * time.Second):
				}
				save()
			}
			logf("stopped")
			return nil
		case err := <-stopped: // the watching ended by itself: start it again, slower each time it fails at once
			stop = nil
			if time.Since(last) > time.Minute {
				wait = time.Second
			}
			problem = fmt.Sprint(err)
			save()
			logf("watching stopped (%v); again in %s", err, wait)
			again = time.After(wait)
			wait = min(2*wait, time.Minute)
		case <-again:
			again, last = nil, time.Now()
			if !filterOn() {
				save() // Load reads what's saved
				watch()
			}
		case <-tick.C:
			switch on := filterOn(); {
			case on && stop != nil: // the filter counts now
				stop()
				<-stopped
				problem = ""
				save()
				stop = nil
			case !on && stop == nil && again == nil:
				watch()
				save()
			case !on:
				names = o.Blocking()
				if stop != nil && time.Since(last) > 3*time.Second {
					problem = ""
				}
				save()
			}
		}
	}
}
