package privatize

import (
	"encoding/json"
	"net/http"
)

// The types follow openapi/openapi.json (components.schemas). JSON field names are the API's.
// Nullable strings in the API (a company's id, parent and risk) are "" in Go when null.

// Source is one list or map an answer came from.
type Source struct {
	Name    string   `json:"name"`
	URL     string   `json:"url,omitempty"`
	License string   `json:"license,omitempty"`
	UsedFor []string `json:"used_for,omitempty"`
	List    string   `json:"list,omitempty"`
}

// Stamp says which lists answered: every data answer carries it.
type Stamp struct {
	ListVersion string   `json:"list_version,omitempty"`
	UpdatedAt   string   `json:"updated_at,omitempty"`
	Sources     []Source `json:"sources,omitempty"`
}

// RateLimit is the response's RateLimit-Limit, -Remaining and -Reset (seconds) headers; -1 when a header was empty.
type RateLimit struct {
	Limit     int
	Remaining int
	Reset     int
}

// ResponseInfo describes the HTTP response behind a result.
type ResponseInfo struct {
	StatusCode int
	// RequestID is the Privatize-Request-Id header: quote it when you write to us.
	RequestID string
	// RateLimit is nil when the response had no rate-limit headers.
	RateLimit *RateLimit
	Header    http.Header
}

// CompanySummary is the short form of a company, as lookups and lists give it.
type CompanySummary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Parent    string `json:"parent"`
	Role      string `json:"role"`
	RoleLabel string `json:"role_label"`
	// Risk is Privatize's rating of this kind of service ("high", "medium", "low", or "" when not rated),
	// not a finding about the company.
	Risk  string `json:"risk"`
	Rated bool   `json:"rated"`
	URL   string `json:"url,omitempty"`
}

// ListMatch says which list named a host, and by which name.
type ListMatch struct {
	List  string `json:"list"`
	Name  string `json:"name"`
	Match string `json:"match"` // "exact" or "domain"
}

// NameMatch says which name the company was found by.
type NameMatch struct {
	Name  string `json:"name"`
	Match string `json:"match"`
}

// Domain is the answer to a lookup: which company is behind an address, and which lists name it.
type Domain struct {
	Object        string          `json:"object,omitempty"`
	Host          string          `json:"host"`
	DataCollector bool            `json:"data_collector"`
	Kind          string          `json:"kind"` // data_collector, scam, adult, gambling, service, unlisted, protected
	Lists         []string        `json:"lists"`
	Match         *ListMatch      `json:"match"`
	Company       *CompanySummary `json:"company"`
	CompanyMatch  *NameMatch      `json:"company_match,omitempty"`
	// Error is set only on entries of a DomainList whose name isn't a hostname ("invalid_host").
	Error string `json:"error,omitempty"`
	Stamp
	Response ResponseInfo `json:"-"`
}

// DomainList is the answer to LookupDomains.
type DomainList struct {
	Object string `json:"object"`
	Count  int    `json:"count"`
	// Counted is how many lookups this request was charged (0 on an idempotent replay).
	Counted int      `json:"counted"`
	Data    []Domain `json:"data"`
	Stamp
	Response ResponseInfo `json:"-"`
}

// Company is a company's profile.
type Company struct {
	Object            string   `json:"object"`
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Parent            string   `json:"parent"`
	DataCollector     bool     `json:"data_collector"`
	Role              string   `json:"role"`
	RoleLabel         string   `json:"role_label"`
	Risk              string   `json:"risk"`
	Rated             bool     `json:"rated"`
	Does              string   `json:"does"`
	TypicallyCollects []string `json:"typically_collects"`
	Domains           []string `json:"domains"`
	SDKs              []string `json:"sdks"`
	Stamp
	Response ResponseInfo `json:"-"`
}

// CompanyList is one page of companies.
type CompanyList struct {
	Object  string           `json:"object"`
	Data    []CompanySummary `json:"data"`
	HasMore bool             `json:"has_more"`
	Stamp
	Response ResponseInfo `json:"-"`
}

// LinkMatch says which name of a link is listed, and on which lists.
type LinkMatch struct {
	Name  string   `json:"name"`
	Match string   `json:"match"`
	Lists []string `json:"lists"`
}

// LinkCheck is the answer to CheckLink and CheckLinkPrivately.
type LinkCheck struct {
	Object  string     `json:"object"`
	Host    string     `json:"host"`
	Verdict string     `json:"verdict"` // "listed" or "not_listed"
	Match   *LinkMatch `json:"match"`
	Note    string     `json:"note"`
	// Private is true when the answer came from CheckLinkPrivately.
	Private bool `json:"private,omitempty"`
	Stamp
	Response ResponseInfo `json:"-"`
}

// RangeMatch is one full hash in a range: Suffix is the other 59 hex characters; Lists is empty for padding.
type RangeMatch struct {
	Suffix string   `json:"suffix"`
	Lists  []string `json:"lists"`
}

// HashRange is the answer to GET /v1/check/range/{prefix}.
type HashRange struct {
	Object  string       `json:"object"`
	Prefix  string       `json:"prefix"`
	Hash    string       `json:"hash"`
	Padded  bool         `json:"padded"`
	Count   int          `json:"count"`
	Matches []RangeMatch `json:"matches"`
	Stamp
	Response ResponseInfo `json:"-"`
}

// Problem is an RFC 9457 problem details body, as the API sends it.
type Problem struct {
	Type       string   `json:"type"`
	Title      string   `json:"title"`
	Status     int      `json:"status"`
	Code       string   `json:"code"`
	Detail     string   `json:"detail,omitempty"`
	RequestID  string   `json:"request_id,omitempty"`
	Param      string   `json:"param,omitempty"`
	RetryAfter *float64 `json:"retry_after,omitempty"`
}

// ListsVersion is the versions of the weekly lists, the company map and the hourly link feed.
type ListsVersion struct {
	ListVersion string   `json:"list_version"`
	MapVersion  string   `json:"map_version"`
	UpdatedAt   string   `json:"updated_at"`
	Sources     []Source `json:"sources"`
	LinkFeed    struct {
		Version   string `json:"version"`
		UpdatedAt string `json:"updated_at"`
	} `json:"link_feed"`
	Snapshot string       `json:"snapshot"`
	Response ResponseInfo `json:"-"`
}

// SDK is one tracking SDK. Packages maps an ecosystem ("npm", "cocoapods", "gradle", …) to package names.
type SDK struct {
	ID       string              `json:"id"`
	Company  string              `json:"company"`
	Name     string              `json:"name"`
	Packages map[string][]string `json:"-"`
}

// UnmarshalJSON gathers every ecosystem's package names into Packages.
func (s *SDK) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	s.Packages = map[string][]string{}
	for k, v := range raw {
		switch k {
		case "id":
			_ = json.Unmarshal(v, &s.ID)
		case "company":
			_ = json.Unmarshal(v, &s.Company)
		case "name":
			_ = json.Unmarshal(v, &s.Name)
		default:
			var names []string
			if json.Unmarshal(v, &names) == nil {
				s.Packages[k] = names
			}
		}
	}
	return nil
}

// Sdks is the answer to GET /v1/sdks: tracking SDKs by package name, with hints for Apple's privacy label and
// Google's Data safety form by role.
type Sdks struct {
	MapVersion  string                               `json:"map_version"`
	License     string                               `json:"license"`
	HintsByRole map[string]map[string]map[string]any `json:"hints_by_role"`
	SDKs        []SDK                                `json:"sdks"`
	Stamp
	Response ResponseInfo `json:"-"`
}
