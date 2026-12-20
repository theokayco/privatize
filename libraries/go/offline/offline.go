// Package offline answers lookups on this machine from the weekly snapshot, with the same algorithm as the API
// (a port of lists/lib/lookup.mjs). Nothing you look up leaves the machine.
//
//	snap, err := offline.Load("privatize-snapshot.json.gz")
//	d, err := snap.LookupDomain("graph.facebook.com") // same *privatize.Domain as the API gives
//
// MIT License. Copyright 2026 The Okay Company.
package offline

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	privatize "github.com/theokayco/privatize/libraries/go"
	"github.com/theokayco/privatize/libraries/go/internal/lookup"
)

// List bits in the index, as in lookup.mjs.
const (
	collectorExact  = 1
	collectorDomain = 2
	scam            = 4
	adult           = 8
	gambling        = 16
)

var listBits = map[string]int{"data-collectors-exact": collectorExact, "data-collectors": collectorDomain, "scam": scam,
	"adult": adult, "gambling": gambling}

type role struct {
	Label    string   `json:"label"`
	Risk     *string  `json:"risk"`
	Does     string   `json:"does"`
	Collects []string `json:"collects"`
}

type company struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Parent        *string  `json:"parent"`
	Role          string   `json:"role"`
	DataCollector bool     `json:"data_collector"`
	Domains       []string `json:"domains"`
	SDKs          []string `json:"sdks"`
}

type snapshot struct {
	Format        int                 `json:"format"`
	ListVersion   string              `json:"list_version"`
	MapVersion    string              `json:"map_version"`
	UpdatedAt     string              `json:"updated_at"`
	Sources       []privatize.Source  `json:"sources"`
	SharedEndings []string            `json:"shared_endings"`
	Protected     []string            `json:"protected"`
	Roles         map[string]role     `json:"roles"`
	Companies     []company           `json:"companies"`
	Lists         map[string][]string `json:"lists"`
}

type entry struct {
	l int
	c string
}

// Lookup is a loaded snapshot. It is safe for concurrent use.
type Lookup struct {
	ListVersion string
	MapVersion  string
	UpdatedAt   string
	Sources     []privatize.Source

	index     map[string]*entry
	companies map[string]*company
	roles     map[string]role
	shared    map[string]bool
	protected map[string]bool
}

// Load reads a snapshot file (gzip JSON as GET /v1/snapshot serves it, or plain JSON).
func Load(path string) (*Lookup, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return LoadBytes(b)
}

// LoadBytes reads a snapshot from its bytes (gzip or plain JSON).
func LoadBytes(b []byte) (*Lookup, error) {
	if len(b) > 1 && b[0] == 0x1f && b[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		if b, err = io.ReadAll(zr); err != nil {
			return nil, err
		}
	}
	var s snapshot
	if err := json.Unmarshal(b, &s); err != nil || s.Lists == nil || s.Companies == nil {
		return nil, &privatize.Error{Code: "invalid_snapshot", Title: "That isn't a Privatize snapshot."}
	}
	return fromSnapshot(&s), nil
}

// DownloadOptions are settings for Download. Empty fields fall back to PRIVATIZE_API_BASE / PRIVATIZE_API_KEY.
type DownloadOptions struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
	// SaveTo, when set, is a path the gzip bytes are written to as well.
	SaveTo string
}

// Download fetches the snapshot's gzip bytes from GET /v1/snapshot (free). Pass them to LoadBytes.
func Download(ctx context.Context, opts DownloadOptions) ([]byte, error) {
	base := opts.BaseURL
	if base == "" {
		base = os.Getenv("PRIVATIZE_API_BASE")
	}
	if base == "" {
		base = privatize.DefaultBaseURL
	}
	key := opts.APIKey
	if key == "" {
		key = os.Getenv("PRIVATIZE_API_KEY")
	}
	hc := opts.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 2 * time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/v1/snapshot", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/gzip")
	req.Header.Set("User-Agent", "privatize-go/"+privatize.Version)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, &privatize.Error{Code: "connection_error", Title: "Couldn't download the snapshot.", Detail: err.Error(), Err: err}
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, &privatize.Error{Code: "connection_error", Title: "Couldn't download the snapshot.", Detail: err.Error(), Err: err}
	}
	if res.StatusCode != 200 {
		return nil, privatize.ErrorFromResponse(res.StatusCode, b, res.Header)
	}
	if opts.SaveTo != "" {
		if err := os.WriteFile(opts.SaveTo, b, 0o644); err != nil {
			return nil, err
		}
	}
	return b, nil
}

func fromSnapshot(s *snapshot) *Lookup {
	l := &Lookup{ListVersion: s.ListVersion, MapVersion: s.MapVersion, UpdatedAt: s.UpdatedAt, Sources: s.Sources,
		index: map[string]*entry{}, companies: map[string]*company{}, roles: s.Roles, shared: map[string]bool{}, protected: map[string]bool{}}
	get := func(n string) *entry {
		e := l.index[n]
		if e == nil {
			e = &entry{}
			l.index[n] = e
		}
		return e
	}
	for name, list := range s.Lists {
		for _, n := range list {
			get(n).l |= listBits[name]
		}
	}
	for i := range s.Companies {
		c := &s.Companies[i]
		for _, d := range c.Domains {
			get(d).c = c.ID
		}
		l.companies[c.ID] = c
	}
	for _, e := range s.SharedEndings {
		l.shared[e] = true
	}
	for _, p := range s.Protected {
		l.protected[p] = true
	}
	return l
}

// Companies is how many companies the snapshot names.
func (l *Lookup) Companies() int { return len(l.companies) }

// LookupDomain gives the same answer GET /v1/domain/{host} gives, worked out here.
func (l *Lookup) LookupDomain(host string) (*privatize.Domain, error) {
	d, ok := l.resolve(host)
	if !ok {
		return nil, &privatize.Error{Code: "invalid_host", Title: "That isn't a domain or hostname.", Param: "host"}
	}
	d.Object = "domain"
	d.Stamp = privatize.Stamp{ListVersion: l.ListVersion, UpdatedAt: l.UpdatedAt, Sources: l.Sources}
	return d, nil
}

// LookupDomains gives the same answer POST /v1/domains gives (repeats answered once, invalid names marked).
func (l *Lookup) LookupDomains(hosts []string) (*privatize.DomainList, error) {
	if len(hosts) == 0 {
		return nil, &privatize.Error{Code: "missing_domains", Title: "Send at least one domain.", Param: "domains"}
	}
	if len(hosts) > privatize.MaxBatch {
		return nil, &privatize.Error{Code: "too_many_domains", Title: fmt.Sprintf("At most %d domains a request.", privatize.MaxBatch), Param: "domains"}
	}
	seen := map[string]bool{}
	out := &privatize.DomainList{Object: "list", Data: []privatize.Domain{},
		Stamp: privatize.Stamp{ListVersion: l.ListVersion, UpdatedAt: l.UpdatedAt, Sources: l.Sources}}
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if seen[h] {
			continue
		}
		seen[h] = true
		if d, ok := l.resolve(h); ok {
			out.Data = append(out.Data, *d)
		} else {
			out.Data = append(out.Data, privatize.Domain{Host: h, Error: "invalid_host"})
		}
	}
	out.Count = len(out.Data)
	return out, nil
}

func (l *Lookup) resolve(input string) (*privatize.Domain, bool) {
	host, ok := lookup.NormalizeHost(input)
	if !ok {
		return nil, false
	}
	r := &privatize.Domain{Host: host, Kind: "unlisted", Lists: []string{}}
	if lookup.IsIP(host) {
		return r, true
	}
	if l.protected[host] {
		r.Kind = "protected"
		return r, true
	}
	add := func(list, name, match string) {
		found := false
		for _, x := range r.Lists {
			if x == list {
				found = true
			}
		}
		if !found {
			r.Lists = append(r.Lists, list)
		}
		if r.Match == nil {
			r.Match = &privatize.ListMatch{List: list, Name: name, Match: match}
		}
	}
	companyID, companyRule := "", ""
	for _, name := range lookup.Suffixes(host) {
		e := l.index[name]
		if e == nil {
			continue
		}
		exact := name == host
		m := "domain"
		if exact {
			m = "exact"
		}
		if e.l&collectorExact != 0 && exact {
			add("data_collectors", name, "exact")
		}
		if e.l&collectorDomain != 0 {
			add("data_collectors", name, m)
		}
		if e.l&scam != 0 {
			add("scam", name, m)
		}
		if e.l&adult != 0 {
			add("adult", name, m)
		}
		if e.l&gambling != 0 {
			add("gambling", name, m)
		}
		if e.c != "" && companyID == "" {
			companyID, companyRule = e.c, name
		}
	}
	has := func(list string) bool {
		for _, x := range r.Lists {
			if x == list {
				return true
			}
		}
		return false
	}
	c := l.companies[companyID]
	if c != nil {
		r.Company = l.summary(c)
		m := "domain"
		if companyRule == host {
			m = "exact"
		}
		r.CompanyMatch = &privatize.NameMatch{Name: companyRule, Match: m}
	}
	inCollectors := has("data_collectors")
	r.DataCollector = inCollectors || (c != nil && c.DataCollector)
	if r.Company == nil && (inCollectors || len(r.Lists) > 0) {
		rl := "other"
		if has("scam") {
			rl = "scam"
		}
		ro := l.roles[rl]
		r.Company = &privatize.CompanySummary{Name: lookup.Registrable(host, l.shared), Role: rl, RoleLabel: ro.Label,
			Risk: deref(ro.Risk), Rated: false}
	}
	switch {
	case has("scam"):
		r.Kind = "scam"
	case r.DataCollector:
		r.Kind = "data_collector"
	case has("adult"):
		r.Kind = "adult"
	case has("gambling"):
		r.Kind = "gambling"
	case c != nil:
		r.Kind = "service"
	default:
		r.Kind = "unlisted"
	}
	return r, true
}

func (l *Lookup) summary(c *company) *privatize.CompanySummary {
	ro, ok := l.roles[c.Role]
	if !ok {
		ro = l.roles["other"]
	}
	return &privatize.CompanySummary{ID: c.ID, Name: c.Name, Parent: deref(c.Parent), Role: c.Role, RoleLabel: ro.Label,
		Risk: deref(ro.Risk), Rated: ro.Risk != nil, URL: "/v1/company/" + c.ID}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
