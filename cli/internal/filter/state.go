package filter

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// State is what the filter keeps between runs, in Dir()/state.json. It holds no addresses anyone visited.
type State struct {
	Version string `json:"version"` // of the privatize that turned the filter on
	On      int64  `json:"on"`      // when, Unix seconds
	Addr    string `json:"addr"`
	// Saved is each network service's own DNS servers before the filter (macOS); empty means "from the network".
	Saved map[string][]string `json:"saved,omitempty"`
	// Upstreams are the DNS servers last seen working, for when the network's can't be read.
	Upstreams []string `json:"upstreams,omitempty"`
	Starts    []int64  `json:"starts,omitempty"`  // recent starts, Unix seconds
	GaveUp    string   `json:"gave_up,omitempty"` // why the filter stopped itself, if it did
	Scams     string   `json:"scams,omitempty"`   // the scam list's version, with CLI Pro
	Page      bool     `json:"page,omitempty"`    // the block page is on (block page on)
}

// Status is what the filter tells everyone, in Dir()/status.json: counts only, never addresses.
type Status struct {
	Version   string   `json:"version"`
	Started   int64    `json:"started"`
	Updated   int64    `json:"updated"`
	Day       string   `json:"day"` // the day the counts are for, local time
	Lookups   int64    `json:"lookups"`
	Blocked   int64    `json:"blocked"`
	Through   int64    `json:"through,omitempty"` // tracking requests that weren't blocked
	Failures  int64    `json:"failures"`
	Hours     []int64  `json:"hours,omitempty"` // blocked in each hour of the day, 24 of them
	Rules     int      `json:"rules"`
	Scams     int      `json:"scams"`
	Learned   int      `json:"learned"`
	Upstreams []string `json:"upstreams"`
	Problem   string   `json:"problem,omitempty"` // why the counter can't count right now
}

// File names in Dir().
const (
	stateFile   = "state.json"
	statusFile  = "status.json"
	ScamsFile   = "scams.txt"
	LearnedFile = "learned.txt"
	TodayFile   = "today.json" // today's counts, for a restart; only an administrator can read it
)

// LoadState reads the filter's state; ok is false when the filter isn't set up.
func LoadState() (State, bool) {
	var st State
	b, err := os.ReadFile(filepath.Join(Dir(), stateFile))
	if err != nil || json.Unmarshal(b, &st) != nil {
		return st, false
	}
	return st, true
}

// SaveState writes the filter's state.
func SaveState(st State) error {
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(Dir(), stateFile), b, 0o644)
}

// LoadStatus reads what the running filter last said; ok is false when there's nothing.
func LoadStatus() (Status, bool) { return loadStatus(Dir()) }

func loadStatus(dir string) (Status, bool) {
	var s Status
	b, err := os.ReadFile(filepath.Join(dir, statusFile))
	if err != nil || json.Unmarshal(b, &s) != nil {
		return s, false
	}
	return s, true
}

func saveStatus(s Status) error { return saveStatusIn(Dir(), s) }

func saveStatusIn(dir string, s Status) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, statusFile), b, 0o644)
}

// WriteToday saves a Tally's counts in dir, for administrators only.
func WriteToday(dir string, b []byte) error {
	return writeAtomic(filepath.Join(dir, TodayFile), b, 0o600)
}

func writeAtomic(path string, b []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// noteStart records a start and says whether the filter has started too often lately (it keeps stopping).
func noteStart(st *State, now time.Time) (tooOften bool) {
	kept := st.Starts[:0]
	for _, t := range st.Starts {
		if now.Unix()-t < 120 {
			kept = append(kept, t)
		}
	}
	st.Starts = append(kept, now.Unix())
	return len(st.Starts) >= 5
}

// ErrUnsupported means this system can't run the filter; block uses the hosts file instead.
var ErrUnsupported = errors.New("the lookup filter isn't available here")

// WriteScams replaces the scam list the running filter blocks; it reads the new one within seconds. nil removes it.
func WriteScams(domains []string, version string) error {
	path := filepath.Join(Dir(), ScamsFile)
	if domains == nil {
		os.Remove(path)
	} else if err := writeAtomic(path, []byte(strings.Join(domains, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	if st, ok := LoadState(); ok {
		st.Scams = version
		return SaveState(st)
	}
	return nil
}
