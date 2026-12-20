// Package scan names the companies in DNS logs: which data collectors the devices in a house tried to reach, how
// often, and from which device. It works offline from the snapshot.
package scan

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/logs"
	"github.com/theokayco/privatize/cli/internal/lookup"
)

// Options filter and shape a scan.
type Options struct {
	Since   time.Time // keep events at or after this time (events with no time are kept)
	Devices []string  // keep only these device addresses
	Top     int       // companies to keep (0 = all)
	Format  logs.Format
	Now     time.Time
}

// HostCount is a name and how often it was asked for.
type HostCount struct {
	Host  string `json:"host"`
	Count int    `json:"count"`
}

// NameCount is a company and how many tracking requests went to it.
type NameCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// CompanyRow is one data collector in the ranking.
type CompanyRow struct {
	Rank             int         `json:"rank"`
	ID               *string     `json:"company_id"`
	Name             string      `json:"company"`
	Parent           *string     `json:"parent"`
	Role             string      `json:"role"`
	RoleLabel        string      `json:"role_label"`
	Risk             *string     `json:"risk"`
	TrackingRequests int         `json:"tracking_requests"`
	Share            float64     `json:"share"` // of all tracking requests, 0–1
	Devices          []string    `json:"devices"`
	TopHosts         []HostCount `json:"top_hosts"`
	Does             string      `json:"does,omitempty"`
	TypicallyCollect []string    `json:"typically_collects,omitempty"`
}

// DeviceRow is one device (client address) in the log.
type DeviceRow struct {
	Device           string      `json:"device"`
	Lookups          int         `json:"lookups"`
	TrackingRequests int         `json:"tracking_requests"`
	DataCollectors   int         `json:"data_collectors"`
	TopCompanies     []NameCount `json:"top_companies"`
}

// FileInfo describes one file read.
type FileInfo struct {
	Path    string `json:"path"`
	Format  string `json:"format"`
	Label   string `json:"label"`
	Lines   int    `json:"lines"`
	Lookups int    `json:"lookups"`
}

// Summary is the result of a scan.
type Summary struct {
	Object           string          `json:"object"`
	Files            []FileInfo      `json:"files"`
	Lookups          int             `json:"lookups"`
	From             *time.Time      `json:"from"`
	To               *time.Time      `json:"to"`
	TrackingRequests int             `json:"tracking_requests"`
	DataCollectors   int             `json:"data_collectors"`
	Share            float64         `json:"share"` // tracking requests out of all lookups, 0–1
	ScamRequests     int             `json:"scam_requests"`
	ScamHosts        []HostCount     `json:"scam_hosts"`
	Companies        []CompanyRow    `json:"companies"`
	Devices          []DeviceRow     `json:"devices"`
	ListVersion      string          `json:"list_version"`
	UpdatedAt        string          `json:"updated_at"`
	Sources          []lookup.Source `json:"sources"`
}

// Input is one log to read.
type Input struct {
	Name   string
	Reader io.Reader
}

type companyAcc struct {
	summary  *lookup.CompanySummary
	requests int
	hosts    map[string]int
	devices  map[string]int
}

type deviceAcc struct {
	lookups  int
	requests int
	byCo     map[string]int
}

// Scanner accumulates events from one or more logs.
type Scanner struct {
	ix        *lookup.Index
	opt       Options
	cache     map[string]lookup.Result
	companies map[string]*companyAcc
	devices   map[string]*deviceAcc
	scam      map[string]int
	sum       Summary
	keep      map[string]bool
}

// New makes a scanner.
func New(ix *lookup.Index, opt Options) *Scanner {
	if opt.Now.IsZero() {
		opt.Now = time.Now()
	}
	s := &Scanner{ix: ix, opt: opt, cache: map[string]lookup.Result{}, companies: map[string]*companyAcc{},
		devices: map[string]*deviceAcc{}, scam: map[string]int{}}
	if len(opt.Devices) > 0 {
		s.keep = map[string]bool{}
		for _, d := range opt.Devices {
			s.keep[d] = true
		}
	}
	return s
}

// Resolve looks a host up once per scan.
func (s *Scanner) Resolve(host string) lookup.Result {
	if r, ok := s.cache[host]; ok {
		return r
	}
	r := s.ix.Resolve(host)
	s.cache[host] = r
	return r
}

// Add counts one event. It returns the lookup answer and whether the event was kept.
func (s *Scanner) Add(e logs.Event) (lookup.Result, bool) {
	if !s.opt.Since.IsZero() && !e.Time.IsZero() && e.Time.Before(s.opt.Since) {
		return lookup.Result{}, false
	}
	if s.keep != nil && !s.keep[e.Client] {
		return lookup.Result{}, false
	}
	r := s.Resolve(e.Host)
	if r.Error != "" {
		return r, false
	}
	s.sum.Lookups++
	if !e.Time.IsZero() {
		t := e.Time
		if s.sum.From == nil || t.Before(*s.sum.From) {
			s.sum.From = &t
		}
		if s.sum.To == nil || t.After(*s.sum.To) {
			t2 := t
			s.sum.To = &t2
		}
	}
	var dev *deviceAcc
	if e.Client != "" {
		dev = s.devices[e.Client]
		if dev == nil {
			dev = &deviceAcc{byCo: map[string]int{}}
			s.devices[e.Client] = dev
		}
		dev.lookups++
	}
	switch r.Kind {
	case "data_collector":
		s.sum.TrackingRequests++
		key := r.Company.Key()
		c := s.companies[key]
		if c == nil {
			c = &companyAcc{summary: r.Company, hosts: map[string]int{}, devices: map[string]int{}}
			s.companies[key] = c
		}
		c.requests++
		c.hosts[r.Host]++
		if dev != nil {
			c.devices[e.Client]++
			dev.requests++
			dev.byCo[key]++
		}
	case "scam":
		s.sum.ScamRequests++
		s.scam[r.Host]++
	}
	return r, true
}

// ReadAll reads logs into the scanner.
func (s *Scanner) ReadAll(inputs []Input) error {
	for _, in := range inputs {
		before := s.sum.Lookups
		st, err := logs.Read(in.Reader, s.opt.Format, s.opt.Now, func(e logs.Event) { s.Add(e) })
		if err != nil {
			return fmt.Errorf("%s: %w", in.Name, err)
		}
		s.sum.Files = append(s.sum.Files, FileInfo{Path: in.Name, Format: string(st.Format), Label: st.Format.Label(filepath.Base(in.Name)),
			Lines: st.Lines, Lookups: s.sum.Lookups - before})
	}
	return nil
}

// Files opens files ("-" is standard input) as inputs. The caller closes them.
func Files(paths []string) ([]Input, func(), error) {
	var inputs []Input
	var files []*os.File
	closeAll := func() {
		for _, f := range files {
			f.Close()
		}
	}
	for _, p := range paths {
		if p == "-" {
			inputs = append(inputs, Input{Name: "standard input", Reader: os.Stdin})
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			closeAll()
			return nil, nil, err
		}
		if fi, err := f.Stat(); err == nil && fi.IsDir() {
			f.Close()
			closeAll()
			return nil, nil, fmt.Errorf("%s is a folder; give a log file", p)
		}
		files = append(files, f)
		inputs = append(inputs, Input{Name: p, Reader: f})
	}
	return inputs, closeAll, nil
}

// Summary ranks what was counted.
func (s *Scanner) Summary() Summary {
	sum := s.sum
	sum.Object = "scan"
	sum.ListVersion, sum.UpdatedAt, sum.Sources = s.ix.ListVersion, s.ix.UpdatedAt, s.ix.Sources
	sum.DataCollectors = len(s.companies)
	if sum.Lookups > 0 {
		sum.Share = float64(sum.TrackingRequests) / float64(sum.Lookups)
	}
	if sum.Files == nil {
		sum.Files = []FileInfo{}
	}

	keys := make([]string, 0, len(s.companies))
	for k := range s.companies {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := s.companies[keys[i]], s.companies[keys[j]]
		if a.requests != b.requests {
			return a.requests > b.requests
		}
		return strings.ToLower(a.summary.Name) < strings.ToLower(b.summary.Name)
	})
	names := map[string]string{}
	for _, k := range keys {
		names[k] = s.companies[k].summary.Name
	}
	if s.opt.Top > 0 && len(keys) > s.opt.Top {
		keys = keys[:s.opt.Top]
	}
	sum.Companies = []CompanyRow{}
	for i, k := range keys {
		c := s.companies[k]
		role := s.ix.Roles[c.summary.Role]
		row := CompanyRow{Rank: i + 1, ID: c.summary.ID, Name: c.summary.Name, Parent: c.summary.Parent, Role: c.summary.Role,
			RoleLabel: c.summary.RoleLabel, Risk: c.summary.Risk, TrackingRequests: c.requests,
			Share: float64(c.requests) / float64(max(1, sum.TrackingRequests)), Devices: sortedKeys(c.devices),
			TopHosts: topHosts(c.hosts, 3), Does: role.Does, TypicallyCollect: role.Collects}
		sum.Companies = append(sum.Companies, row)
	}

	sum.Devices = []DeviceRow{}
	devs := make([]string, 0, len(s.devices))
	for d := range s.devices {
		devs = append(devs, d)
	}
	sort.Slice(devs, func(i, j int) bool {
		a, b := s.devices[devs[i]], s.devices[devs[j]]
		if a.requests != b.requests {
			return a.requests > b.requests
		}
		return devs[i] < devs[j]
	})
	for _, d := range devs {
		a := s.devices[d]
		row := DeviceRow{Device: d, Lookups: a.lookups, TrackingRequests: a.requests, DataCollectors: len(a.byCo), TopCompanies: []NameCount{}}
		for _, hc := range topHosts(a.byCo, 3) {
			row.TopCompanies = append(row.TopCompanies, NameCount{Name: names[hc.Host], Count: hc.Count})
		}
		sum.Devices = append(sum.Devices, row)
	}
	sum.ScamHosts = topHosts(s.scam, 10)
	return sum
}

func sortedKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func topHosts(m map[string]int, n int) []HostCount {
	out := make([]HostCount, 0, len(m))
	for k, v := range m {
		out = append(out, HostCount{k, v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Host < out[j].Host
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}
