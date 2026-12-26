package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/logs"
	"github.com/theokayco/privatize/cli/internal/lookup"
)

// What's counted while privatize isn't open. The filter and the counter (filter.RunCounter) each keep a tally: it
// counts exactly as live does, since it is a live view nobody looks at. Live and the menu ask for it when they open
// and carry on from there.

// counted is a tally as it's sent and saved.
type counted struct {
	Day       string           `json:"day"`
	Began     int64            `json:"began"` // when counting began today, Unix milliseconds
	At        int64            `json:"at"`    // the last lookup in here
	Lookups   int              `json:"lookups"`
	Blocked   int              `json:"blocked"`
	Through   int              `json:"through"` // tracking requests that weren't blocked
	Scam      int              `json:"scam,omitempty"`
	Hours     []int64          `json:"hours"`
	Companies []countedCompany `json:"companies"`
	Recent    []countedEvent   `json:"recent,omitempty"` // sent, never saved
	Total     totals           `json:"total"`
}

type countedCompany struct {
	Key     string         `json:"key"`
	Name    string         `json:"name"`
	Count   int            `json:"count"`
	Blocked int            `json:"blocked"`
	Last    int64          `json:"last"`
	Hosts   map[string]int `json:"hosts,omitempty"`
}

type countedEvent struct {
	At     int64  `json:"at"`
	Host   string `json:"host"`
	Name   string `json:"name"`
	Scam   bool   `json:"scam,omitempty"`
	Status string `json:"status,omitempty"`
}

// totals are since counting began on this computer, today included.
type totals struct {
	Since     int64                    `json:"since"` // Unix seconds
	Lookups   int                      `json:"lookups"`
	Blocked   int                      `json:"blocked"`
	Through   int                      `json:"through"`
	Companies map[string]*companyTotal `json:"companies"`
}

type companyTotal struct {
	Name    string `json:"name"`
	Blocked int    `json:"blocked"`
	Through int    `json:"through"`
}

type tally struct {
	mu     sync.Mutex
	ix     *lookup.Index
	v      *liveView
	day    string
	at     int64
	hours  []int64
	before totals // up to last night
	now    func() time.Time
}

func newTally(ix *lookup.Index, now func() time.Time) *tally {
	t := &tally{ix: ix, now: now, before: totals{Since: now().Unix(), Companies: map[string]*companyTotal{}}}
	t.fresh(now())
	return t
}

// fresh starts a day.
func (t *tally) fresh(now time.Time) {
	v := newLiveView(t.ix, "", "", false, now)
	v.here, v.addNote = true, "a tally blocks nothing"
	if t.v != nil {
		v.setBlocking(t.v.blocking, t.v.blocked, nil)
	}
	t.v, t.day, t.hours = v, now.Format("2006-01-02"), make([]int64, 24)
}

// turn moves on to a new day when there is one.
func (t *tally) turn(now time.Time) {
	if now.Format("2006-01-02") != t.day {
		t.before = t.total()
		t.fresh(now)
	}
}

func (t *tally) total() totals { return t.before.plus(t.v) }

// plus is b with what v counted.
func (b totals) plus(v *liveView) totals {
	out := totals{Since: b.Since, Lookups: b.Lookups + v.lookups, Blocked: b.Blocked + v.stopped, Through: b.Through + v.tracking,
		Companies: make(map[string]*companyTotal, len(b.Companies))}
	for k, c := range b.Companies {
		x := *c
		out.Companies[k] = &x
	}
	for k, c := range v.companies {
		x := out.Companies[k]
		if x == nil {
			x = &companyTotal{}
			out.Companies[k] = x
		}
		x.Name = c.sum.Name
		x.Blocked += c.blocked
		x.Through += c.count - c.blocked
	}
	return out
}

// minus takes what v counted out again.
func (b totals) minus(v *liveView) totals {
	out := b.plus(newLiveView(nil, "", "", false, time.Time{}))
	out.Lookups, out.Blocked, out.Through = max(0, b.Lookups-v.lookups), max(0, b.Blocked-v.stopped), max(0, b.Through-v.tracking)
	for k, c := range v.companies {
		if x := out.Companies[k]; x != nil {
			x.Blocked, x.Through = max(0, x.Blocked-c.blocked), max(0, x.Through-(c.count-c.blocked))
		}
	}
	return out
}

// top is the companies with the most blocked, or the most requests when nothing is.
func (b totals) top() []companyTotal {
	var out []companyTotal
	for _, c := range b.Companies {
		if n := c.count(b.Blocked > 0); n > 0 {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		x, y := out[i].count(b.Blocked > 0), out[j].count(b.Blocked > 0)
		return x > y || x == y && out[i].Name < out[j].Name
	})
	return out
}

func (c companyTotal) count(blocked bool) int {
	if blocked {
		return c.Blocked
	}
	return c.Through
}

func (t *tally) setBlocking(names int) {
	t.mu.Lock()
	t.v.setBlocking(names > 0, names, nil)
	t.mu.Unlock()
}

// See counts one lookup.
func (t *tally) See(e filter.Event) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	t.turn(now)
	at := time.UnixMilli(e.Time)
	t.at = max(t.at, e.Time)
	was := t.v.headline()
	t.v.add(logs.Event{Time: at, Host: e.Name, Type: e.Type, Blocked: e.Blocked}, now)
	if len(e.Aliases) > 0 {
		t.v.add(logs.Event{Time: at, Host: e.Name, Aliases: e.Aliases}, now)
	}
	t.hours[now.Hour()] += int64(t.v.headline() - was)
	t.v.pending, t.v.asking = nil, map[string]bool{}
}

func (t *tally) Counts() (lookups, blocked, through int64, hours []int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.turn(t.now())
	return int64(t.v.lookups), int64(t.v.stopped), int64(t.v.tracking), append([]int64(nil), t.hours...)
}

func (t *tally) counted() counted {
	t.turn(t.now())
	v := t.v
	c := counted{Day: t.day, Began: v.began.UnixMilli(), At: t.at, Lookups: v.lookups, Blocked: v.stopped, Through: v.tracking, Scam: v.scam,
		Hours: t.hours, Total: t.total()}
	for _, x := range v.ranking() {
		c.Companies = append(c.Companies, countedCompany{Key: x.key, Name: x.sum.Name, Count: x.count, Blocked: x.blocked, Last: x.last.UnixMilli(), Hosts: x.hosts})
	}
	return c
}

func (t *tally) Today() json.RawMessage {
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.counted()
	for _, e := range t.v.recent {
		c.Recent = append(c.Recent, countedEvent{At: e.at.UnixMilli(), Host: e.host, Name: e.name, Scam: e.scam, Status: e.status})
	}
	b, err := json.Marshal(c)
	if err != nil {
		return nil
	}
	return b
}

// Save keeps numbers and data collectors, never a site someone visited: an address that only leads to a data collector
// is the site's own, so it's counted and not named.
func (t *tally) Save(dir string) {
	t.mu.Lock()
	c := t.counted()
	for i := range c.Companies {
		hosts := map[string]int{}
		for h, n := range c.Companies[i].Hosts {
			if t.v.resolve(h).DataCollector {
				hosts[h] = n
			}
		}
		c.Companies[i].Hosts = hosts
	}
	b, err := json.Marshal(c)
	t.mu.Unlock()
	if err == nil {
		filter.WriteToday(dir, b)
	}
}

// Load carries on from what Save kept.
func (t *tally) Load(dir string) {
	b, err := os.ReadFile(filepath.Join(dir, filter.TodayFile))
	if err != nil {
		return
	}
	var c counted
	if json.Unmarshal(b, &c) != nil || c.Day == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if c.Total.Companies == nil {
		c.Total.Companies = map[string]*companyTotal{}
	}
	now := t.now()
	t.fresh(now)
	if c.Day != t.day {
		t.before = c.Total
		return
	}
	t.v.carryOn(c)
	t.before = t.v.before
	t.at = c.At
	copy(t.hours, c.Hours)
}

// carryOn starts a view from what's been counted today.
func (v *liveView) carryOn(c counted) {
	v.resumed, v.day, v.began = true, c.Day, time.UnixMilli(c.Began)
	v.lookups, v.stopped, v.tracking, v.scam = c.Lookups, c.Blocked, c.Through, c.Scam
	v.companies, v.recent, v.seenTo = map[string]*liveCompany{}, nil, c.At
	v.hours = make([]int64, 24)
	copy(v.hours, c.Hours)
	for _, x := range c.Companies {
		sum := &lookup.CompanySummary{Name: x.Name, Fallback: true}
		if m := v.ix.Company(x.Key); m != nil {
			s := v.ix.Summary(m)
			sum = &s
		} else {
			for h := range x.Hosts {
				if r := v.resolve(h); r.Company != nil && r.Company.Key() == x.Key {
					sum = r.Company
				}
			}
		}
		hosts := x.Hosts
		if hosts == nil {
			hosts = map[string]int{}
		}
		v.companies[x.Key] = &liveCompany{key: x.Key, sum: sum, count: x.Count, blocked: x.Blocked, shown: float64(x.Count), last: time.UnixMilli(x.Last), hosts: hosts}
	}
	for _, e := range c.Recent {
		v.recent = append(v.recent, liveEvent{at: time.UnixMilli(e.At), host: e.Host, name: e.Name, scam: e.Scam, status: e.Status})
	}
	if c.Total.Companies == nil {
		c.Total.Companies = map[string]*companyTotal{}
	}
	v.before = c.Total.minus(v)
	v.shown = float64(v.headline())
}
