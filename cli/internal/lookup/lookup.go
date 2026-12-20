// Package lookup names the company behind an address. It is a port of lists/lib/lookup.mjs and must give the same
// answers: normalizeHost, suffixes, registrable, resolve, profile and linkCandidates.
package lookup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

// List bits, as in lookup.mjs.
const (
	ListCollectorExact  = 1
	ListCollectorDomain = 2
	ListScam            = 4
	ListAdult           = 8
	ListGambling        = 16
)

// Role describes what a kind of company does.
type Role struct {
	Label    string   `json:"label"`
	Risk     *string  `json:"risk"`
	Gist     string   `json:"gist,omitempty"`
	Does     string   `json:"does,omitempty"`
	Collects []string `json:"collects,omitempty"`
}

// Company is one entry of the company map.
type Company struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Parent        *string  `json:"parent"`
	Role          string   `json:"role"`
	DataCollector bool     `json:"data_collector"`
	Domains       []string `json:"domains"`
	SDKs          []string `json:"sdks,omitempty"`
}

// Source names where the data comes from and under which licence.
type Source struct {
	Name    string   `json:"name"`
	URL     string   `json:"url"`
	License string   `json:"license"`
	UsedFor []string `json:"used_for,omitempty"`
}

// Snapshot is the parsed offline snapshot (privatize-snapshot.json).
type Snapshot struct {
	Format        int                 `json:"format"`
	ListVersion   string              `json:"list_version"`
	MapVersion    string              `json:"map_version"`
	UpdatedAt     string              `json:"updated_at"`
	Sources       []Source            `json:"sources"`
	License       string              `json:"license"`
	SharedEndings []string            `json:"shared_endings"`
	Protected     []string            `json:"protected"`
	Roles         map[string]Role     `json:"roles"`
	Companies     []Company           `json:"companies"`
	Lists         map[string][]string `json:"lists"`
}

type entry struct {
	bits    uint8
	company string
}

// Index answers lookups from a snapshot (fromSnapshot in lookup.mjs).
type Index struct {
	entries     map[string]entry
	companies   map[string]*Company
	order       []*Company
	Roles       map[string]Role
	shared      map[string]bool
	protected   map[string]bool
	ListVersion string
	MapVersion  string
	UpdatedAt   string
	Sources     []Source
	License     string
	ListSizes   map[string]int
}

var listBits = map[string]uint8{
	"data-collectors-exact": ListCollectorExact,
	"data-collectors":       ListCollectorDomain,
	"scam":                  ListScam,
	"adult":                 ListAdult,
	"gambling":              ListGambling,
}

// FromSnapshot builds the index.
func FromSnapshot(s *Snapshot) *Index {
	n := 0
	for _, l := range s.Lists {
		n += len(l)
	}
	ix := &Index{
		entries:   make(map[string]entry, n),
		companies: make(map[string]*Company, len(s.Companies)),
		Roles:     s.Roles, shared: map[string]bool{}, protected: map[string]bool{},
		ListVersion: s.ListVersion, MapVersion: s.MapVersion, UpdatedAt: s.UpdatedAt, Sources: s.Sources, License: s.License,
		ListSizes: map[string]int{},
	}
	if ix.Roles == nil {
		ix.Roles = map[string]Role{}
	}
	for name, list := range s.Lists {
		bit := listBits[name]
		ix.ListSizes[name] = len(list)
		for _, h := range list {
			e := ix.entries[h]
			e.bits |= bit
			ix.entries[h] = e
		}
	}
	for i := range s.Companies {
		c := &s.Companies[i]
		for _, d := range c.Domains {
			e := ix.entries[d]
			e.company = c.ID
			ix.entries[d] = e
		}
		if _, seen := ix.companies[c.ID]; !seen {
			ix.order = append(ix.order, c)
		}
		ix.companies[c.ID] = c
	}
	for _, e := range s.SharedEndings {
		ix.shared[e] = true
	}
	for _, p := range s.Protected {
		ix.protected[p] = true
	}
	return ix
}

// Company returns a company by id.
func (ix *Index) Company(id string) *Company { return ix.companies[id] }

// Companies returns every company in map order.
func (ix *Index) Companies() []*Company { return ix.order }

// IsProtected says whether a host is one people rely on (never reported).
func (ix *Index) IsProtected(host string) bool { return ix.protected[host] }

// Match says which list named a host first.
type Match struct {
	List  string `json:"list"`
	Name  string `json:"name"`
	Match string `json:"match"`
}

// CompanyMatch says which name in the company map matched.
type CompanyMatch struct {
	Name  string `json:"name"`
	Match string `json:"match"`
}

// CompanySummary is the short company record in a lookup answer.
type CompanySummary struct {
	ID        *string
	Name      string
	Parent    *string
	Role      string
	RoleLabel string
	Risk      *string
	Rated     bool
	URL       string
	// Fallback is true for a company made up from the registrable name, when no map entry names it.
	Fallback bool
}

// MarshalJSON writes the same keys, in the same order, as lookup.mjs.
func (c CompanySummary) MarshalJSON() ([]byte, error) {
	if c.Fallback {
		return json.Marshal(struct {
			ID        *string `json:"id"`
			Name      string  `json:"name"`
			Role      string  `json:"role"`
			RoleLabel string  `json:"role_label"`
			Risk      *string `json:"risk"`
			Rated     bool    `json:"rated"`
		}{c.ID, c.Name, c.Role, c.RoleLabel, c.Risk, c.Rated})
	}
	return json.Marshal(struct {
		ID        *string `json:"id"`
		Name      string  `json:"name"`
		Parent    *string `json:"parent"`
		Role      string  `json:"role"`
		RoleLabel string  `json:"role_label"`
		Risk      *string `json:"risk"`
		Rated     bool    `json:"rated"`
		URL       string  `json:"url"`
	}{c.ID, c.Name, c.Parent, c.Role, c.RoleLabel, c.Risk, c.Rated, c.URL})
}

// Key groups answers by company: the id, or the made-up name.
func (c *CompanySummary) Key() string {
	if c.ID != nil {
		return *c.ID
	}
	return "~" + c.Name
}

// RiskText is the risk in words, or "" when the role isn't rated.
func (c *CompanySummary) RiskText() string {
	if c == nil || c.Risk == nil {
		return ""
	}
	return *c.Risk
}

// Result is one lookup answer.
type Result struct {
	Input         string          `json:"-"`
	Error         string          `json:"-"`
	Host          string          `json:"host"`
	DataCollector bool            `json:"data_collector"`
	Kind          string          `json:"kind"`
	Lists         []string        `json:"lists"`
	Match         *Match          `json:"match"`
	Company       *CompanySummary `json:"company"`
	CompanyMatch  *CompanyMatch   `json:"company_match,omitempty"`
}

// MarshalJSON writes {input, error} for addresses that aren't hostnames.
func (r Result) MarshalJSON() ([]byte, error) {
	if r.Error != "" {
		return json.Marshal(struct {
			Input string `json:"input"`
			Error string `json:"error"`
		}{r.Input, r.Error})
	}
	type plain Result
	return json.Marshal(plain(r))
}

// Resolve looks one host up (resolve in lookup.mjs).
func (ix *Index) Resolve(input string) Result {
	host, ok := NormalizeHost(input)
	if !ok {
		return Result{Input: input, Error: "invalid_host"}
	}
	r := Result{Input: input, Host: host, Kind: "unlisted", Lists: []string{}}
	if IsIP(host) {
		return r
	}
	if ix.protected[host] {
		r.Kind = "protected"
		return r
	}
	companyID, companyRule := "", ""
	for _, name := range Suffixes(host) {
		e, found := ix.entries[name]
		if !found {
			continue
		}
		exact := name == host
		how := "domain"
		if exact {
			how = "exact"
		}
		if e.bits&ListCollectorExact != 0 && exact {
			addList(&r, "data_collectors", name, "exact")
		}
		if e.bits&ListCollectorDomain != 0 {
			addList(&r, "data_collectors", name, how)
		}
		if e.bits&ListScam != 0 {
			addList(&r, "scam", name, how)
		}
		if e.bits&ListAdult != 0 {
			addList(&r, "adult", name, how)
		}
		if e.bits&ListGambling != 0 {
			addList(&r, "gambling", name, how)
		}
		if e.company != "" && companyID == "" {
			companyID, companyRule = e.company, name
		}
	}

	var company *Company
	if companyID != "" {
		company = ix.companies[companyID]
	}
	if company != nil {
		s := ix.Summary(company)
		r.Company = &s
		m := "domain"
		if companyRule == host {
			m = "exact"
		}
		r.CompanyMatch = &CompanyMatch{Name: companyRule, Match: m}
	}
	inCollectors := r.has("data_collectors")
	r.DataCollector = inCollectors || (company != nil && company.DataCollector)
	if r.Company == nil && (inCollectors || len(r.Lists) > 0) {
		name := Registrable(host, ix.shared)
		role := "other"
		if r.has("scam") {
			role = "scam"
		}
		ro := ix.Roles[role]
		r.Company = &CompanySummary{Name: name, Role: role, RoleLabel: ro.Label, Risk: ro.Risk, Rated: false, Fallback: true}
	}
	switch {
	case r.has("scam"):
		r.Kind = "scam"
	case r.DataCollector:
		r.Kind = "data_collector"
	case r.has("adult"):
		r.Kind = "adult"
	case r.has("gambling"):
		r.Kind = "gambling"
	case company != nil:
		r.Kind = "service"
	default:
		r.Kind = "unlisted"
	}
	return r
}

func (r *Result) has(list string) bool {
	for _, l := range r.Lists {
		if l == list {
			return true
		}
	}
	return false
}

func addList(r *Result, list, name, match string) {
	if !r.has(list) {
		r.Lists = append(r.Lists, list)
	}
	if r.Match == nil {
		r.Match = &Match{List: list, Name: name, Match: match}
	}
}

func (ix *Index) role(id string) Role {
	if ro, ok := ix.Roles[id]; ok {
		return ro
	}
	return ix.Roles["other"]
}

// Summary is the short company record (summary in lookup.mjs).
func (ix *Index) Summary(c *Company) CompanySummary {
	ro := ix.role(c.Role)
	id := c.ID
	return CompanySummary{ID: &id, Name: c.Name, Parent: c.Parent, Role: c.Role, RoleLabel: ro.Label, Risk: ro.Risk,
		Rated: ro.Risk != nil, URL: "/v1/company/" + c.ID}
}

// Profile is the full company record (profile in lookup.mjs), as /v1/company/{id} answers it.
type Profile struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Parent            *string  `json:"parent"`
	DataCollector     bool     `json:"data_collector"`
	Role              string   `json:"role"`
	RoleLabel         string   `json:"role_label"`
	Risk              *string  `json:"risk"`
	Rated             bool     `json:"rated"`
	Does              string   `json:"does"`
	TypicallyCollects []string `json:"typically_collects"`
	Domains           []string `json:"domains"`
	SDKs              []string `json:"sdks"`
}

// Profile returns the full record for a company.
func (ix *Index) Profile(c *Company) Profile {
	ro := ix.role(c.Role)
	sdks := c.SDKs
	if sdks == nil {
		sdks = []string{}
	}
	collects := ro.Collects
	if collects == nil {
		collects = []string{}
	}
	return Profile{ID: c.ID, Name: c.Name, Parent: c.Parent, DataCollector: c.DataCollector, Role: c.Role,
		RoleLabel: ro.Label, Risk: ro.Risk, Rated: ro.Risk != nil, Does: ro.Does, TypicallyCollects: collects,
		Domains: c.Domains, SDKs: sdks}
}

// ---------------------------------------------------------------------------------------------------------------
// Names

func isJSSpace(r rune) bool {
	return unicode.IsSpace(r) || r == '\ufeff'
}

var specialSchemes = map[string]bool{"http": true, "https": true, "ws": true, "wss": true, "ftp": true, "file": true}

// NormalizeHost lower-cases, strips a trailing dot, a port, a scheme and a path; it returns false for anything that
// isn't a hostname (normalizeHost in lookup.mjs).
func NormalizeHost(input string) (string, bool) {
	s := strings.ToLower(strings.TrimFunc(input, isJSSpace))
	if s == "" {
		return "", false
	}
	if strings.Contains(s, "://") {
		h, ok := urlHostname(s)
		if !ok {
			return "", false
		}
		s = h
	} else {
		s = cut(s, "/")
		s = cut(s, "?")
		s = cut(s, "#")
		if i := strings.LastIndex(s, "@"); i >= 0 {
			s = s[i+1:]
		}
		if strings.HasPrefix(s, "[") && strings.Contains(s[1:], "]") {
			return "", false // IPv6 literal
		}
		s = stripPort(s)
	}
	s = strings.TrimSuffix(s, ".")
	s = strings.TrimPrefix(s, "*.")
	if n := len([]rune(s)); n < 1 || n > 253 {
		return "", false
	}
	if !isASCII(s) {
		a, ok := toASCII(s)
		if !ok {
			return "", false
		}
		s = a
		if strings.HasSuffix(s, ".") { // what new URL(...).hostname keeps; lookup.mjs doesn't strip again
			// (a trailing dot here fails the pattern below, as in lookup.mjs)
		}
	}
	if !validHostname(s) {
		return "", false
	}
	return s, true
}

func cut(s, sep string) string {
	if i := strings.Index(s, sep); i >= 0 {
		return s[:i]
	}
	return s
}

// stripPort removes ":digits" at the end.
func stripPort(s string) string {
	i := strings.LastIndexByte(s, ':')
	if i < 0 || i == len(s)-1 {
		return s
	}
	for _, c := range s[i+1:] {
		if c < '0' || c > '9' {
			return s
		}
	}
	return s[:i]
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// urlHostname does what new URL(s).hostname does for the inputs that matter here.
func urlHostname(s string) (string, bool) {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" && u.Opaque != "" {
		return "", false
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n > 65535 {
			return "", false
		}
	}
	h := u.Hostname()
	if strings.Contains(u.Host, "[") {
		return "[" + h + "]", true // IPv6 literals stay bracketed, and fail the hostname pattern later
	}
	special := specialSchemes[u.Scheme]
	if !special {
		if !isASCII(h) {
			return "", false // opaque hosts are percent-encoded by the URL parser, so they never match
		}
		return h, true
	}
	if h == "" {
		return "", false
	}
	if !isASCII(h) {
		a, ok := toASCII(h)
		if !ok {
			return "", false
		}
		h = a
	}
	for _, c := range h {
		if strings.ContainsRune(forbiddenHostChars, c) {
			return "", false
		}
	}
	if ip, isNum, ok := whatwgIPv4(h); isNum {
		if !ok {
			return "", false
		}
		return ip, true
	}
	return h, true
}

// whatwgIPv4 applies the URL standard's IPv4 rules: a host whose last label is a number is an IPv4 address,
// written in decimal, octal (leading 0) or hex (0x), with 1 to 4 parts.
func whatwgIPv4(h string) (ip string, isNumber bool, ok bool) {
	parts := strings.Split(h, ".")
	if parts[len(parts)-1] == "" && len(parts) > 1 {
		parts = parts[:len(parts)-1]
	}
	last := parts[len(parts)-1]
	if !endsInNumber(last) {
		return "", false, false
	}
	if len(parts) > 4 {
		return "", true, false
	}
	nums := make([]uint64, len(parts))
	for i, p := range parts {
		n, good := parseIPv4Part(p)
		if !good {
			return "", true, false
		}
		nums[i] = n
	}
	for _, n := range nums[:len(nums)-1] {
		if n > 255 {
			return "", true, false
		}
	}
	limit := uint64(1) << (8 * (5 - len(nums)))
	if nums[len(nums)-1] >= limit {
		return "", true, false
	}
	v := nums[len(nums)-1]
	for i, n := range nums[:len(nums)-1] {
		v += n << (8 * (3 - i))
	}
	return strconv.FormatUint(v>>24&255, 10) + "." + strconv.FormatUint(v>>16&255, 10) + "." +
		strconv.FormatUint(v>>8&255, 10) + "." + strconv.FormatUint(v&255, 10), true, true
}

func endsInNumber(p string) bool {
	if p == "" {
		return false
	}
	digits := true
	for _, c := range p {
		if c < '0' || c > '9' {
			digits = false
		}
	}
	if digits {
		return true
	}
	if strings.HasPrefix(p, "0x") {
		for _, c := range p[2:] {
			if !strings.ContainsRune("0123456789abcdef", c) {
				return false
			}
		}
		return true
	}
	return false
}

func parseIPv4Part(p string) (uint64, bool) {
	if p == "" {
		return 0, false
	}
	base := 10
	switch {
	case strings.HasPrefix(p, "0x"):
		base, p = 16, p[2:]
	case len(p) > 1 && p[0] == '0':
		base, p = 8, p[1:]
	}
	if p == "" {
		return 0, true
	}
	n, err := strconv.ParseUint(p, base, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// validHostname is lookup.mjs's pattern: ^[a-z0-9_]([a-z0-9_-]{0,62})(\.[a-z0-9_]([a-z0-9_-]{0,62}))*$
func validHostname(s string) bool {
	if s == "" {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if len(label) < 1 || len(label) > 63 {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			okc := c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_'
			if !okc && !(c == '-' && i > 0) {
				return false
			}
		}
	}
	return true
}

// IsIP says whether a host is a dotted IPv4 address (isIP in lookup.mjs).
func IsIP(host string) bool {
	parts := strings.Split(host, ".")
	if len(parts) != 4 {
		return false
	}
	for _, p := range parts {
		if len(p) < 1 || len(p) > 3 {
			return false
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return false
			}
		}
	}
	return true
}

// Suffixes returns the host and each parent domain above it, most specific first, never a bare top-level name.
func Suffixes(host string) []string {
	labels := strings.Split(host, ".")
	if len(labels) == 1 {
		return []string{host}
	}
	out := make([]string, 0, len(labels)-1)
	for i := 0; i < len(labels)-1; i++ {
		out = append(out, strings.Join(labels[i:], "."))
	}
	return out
}

// Registrable returns the part of a host someone registered ("ads.example.co.uk" -> "example.co.uk").
func Registrable(host string, shared map[string]bool) string {
	labels := strings.Split(host, ".")
	n := 3
	if len(labels)-1 < n {
		n = len(labels) - 1
	}
	for ; n >= 2; n-- {
		if shared[strings.Join(labels[len(labels)-n:], ".")] {
			return strings.Join(labels[len(labels)-(n+1):], ".")
		}
	}
	if len(labels) < 2 {
		return host
	}
	return strings.Join(labels[len(labels)-2:], ".")
}

// SharedEndings returns the index's shared endings set (for Registrable).
func (ix *Index) SharedEndings() map[string]bool { return ix.shared }

// LinkCandidates returns the names a link check hashes: the host and each parent domain, most specific first.
func LinkCandidates(link string) []string {
	host, ok := NormalizeHost(link)
	if !ok {
		return nil
	}
	return Suffixes(host)
}

// SHA256Hex is SHA-256 of a string as lower-case hex.
func SHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
