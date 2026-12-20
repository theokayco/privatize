// Package privatize is the Go client for the Privatize API: name the companies behind an address, check links
// privately, read company profiles. Standard library only.
//
//	client, err := privatize.NewClient("pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01")
//	d, err := client.LookupDomain(ctx, "graph.facebook.com")
//	fmt.Println(d.Company.Name, "·", d.Company.RoleLabel) // Meta · Social network
//
// MIT License. Copyright 2026 The Okay Company.
package privatize

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	mrand "math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/theokayco/privatize/libraries/go/internal/lookup"
)

// Version is this library's version; it is sent in the User-Agent.
const Version = "0.1.0"

// MaxBatch is the most domains LookupDomains takes in one request.
const MaxBatch = 1000

const (
	noteListed    = "On a public scam, phishing or malware list. Lists can be wrong."
	noteNotListed = "Not on our lists. That doesn't prove it's safe."
)

// Client talks to the Privatize API. It is safe for concurrent use.
type Client struct {
	apiKey            string
	baseURL           string
	timeout           time.Duration
	maxRetries        int
	initialRetryDelay time.Duration
	maxRetryDelay     time.Duration
	maxRetryAfter     time.Duration
	httpClient        *http.Client
}

// Option changes a Client's settings.
type Option func(*Client)

// WithBaseURL sets the API address (default: PRIVATIZE_API_BASE, then DefaultBaseURL).
func WithBaseURL(u string) Option { return func(c *Client) { c.baseURL = strings.TrimRight(u, "/") } }

// WithTimeout sets the time allowed for each attempt (default 30 seconds).
func WithTimeout(d time.Duration) Option { return func(c *Client) { c.timeout = d } }

// WithMaxRetries sets how many times a request is retried after the first try (default 2).
func WithMaxRetries(n int) Option { return func(c *Client) { c.maxRetries = n } }

// WithHTTPClient uses your own *http.Client (for proxies, custom transports or tests).
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.httpClient = h } }

// WithInitialRetryDelay sets the first backoff (default 500 ms; it doubles each retry, with jitter).
func WithInitialRetryDelay(d time.Duration) Option {
	return func(c *Client) { c.initialRetryDelay = d }
}

// WithMaxRetryDelay sets the longest backoff (default 8 seconds).
func WithMaxRetryDelay(d time.Duration) Option { return func(c *Client) { c.maxRetryDelay = d } }

// WithMaxRetryAfter sets the longest Retry-After the client waits out before giving up (default 60 seconds).
func WithMaxRetryAfter(d time.Duration) Option { return func(c *Client) { c.maxRetryAfter = d } }

// NewClient makes a client. An empty apiKey means PRIVATIZE_API_KEY.
func NewClient(apiKey string, opts ...Option) (*Client, error) {
	if apiKey == "" {
		apiKey = os.Getenv("PRIVATIZE_API_KEY")
	}
	if apiKey == "" {
		return nil, &Error{Code: "missing_key", Title: "No API key.",
			Detail: "Pass one to privatize.NewClient or set PRIVATIZE_API_KEY. Get a free key, or try the demo key, at " + DocsURL + "."}
	}
	base := os.Getenv("PRIVATIZE_API_BASE")
	if base == "" {
		base = DefaultBaseURL
	}
	c := &Client{apiKey: apiKey, baseURL: strings.TrimRight(base, "/"), timeout: 30 * time.Second, maxRetries: 2,
		initialRetryDelay: 500 * time.Millisecond, maxRetryDelay: 8 * time.Second, maxRetryAfter: 60 * time.Second,
		httpClient: http.DefaultClient}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

// BaseURL is the API address this client calls.
func (c *Client) BaseURL() string { return c.baseURL }

// TestMode is true for pvz_test_ keys: fixed fixture answers, never billed.
func (c *Client) TestMode() bool { return strings.HasPrefix(c.apiKey, "pvz_test_") }

// LookupDomain says which company is behind an address, and which lists name it.
func (c *Client) LookupDomain(ctx context.Context, host string) (*Domain, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, localError("invalid_host", "That isn't a domain or hostname.", "host")
	}
	out := &Domain{}
	return out, c.do(ctx, "GET", "/v1/domain/"+url.PathEscape(host), nil, nil, nil, out)
}

// LookupDomainsParams are optional settings for LookupDomains.
type LookupDomainsParams struct {
	// IdempotencyKey makes a retry safe: a repeat with the same key and body within 24 hours isn't counted again.
	// One is made for you when empty, and reused on every retry.
	IdempotencyKey string
}

// LookupDomains looks up to 1,000 addresses in one request.
func (c *Client) LookupDomains(ctx context.Context, hosts []string, params *LookupDomainsParams) (*DomainList, error) {
	if len(hosts) == 0 {
		return nil, localError("missing_domains", "Send at least one domain.", "domains")
	}
	if len(hosts) > MaxBatch {
		return nil, localError("too_many_domains", fmt.Sprintf("At most %d domains a request.", MaxBatch), "domains")
	}
	key := ""
	if params != nil {
		key = params.IdempotencyKey
	}
	if key == "" {
		key = newUUID()
	}
	out := &DomainList{}
	return out, c.do(ctx, "POST", "/v1/domains", nil, map[string][]string{"domains": hosts},
		map[string]string{"Idempotency-Key": key}, out)
}

// CheckLink checks a link against public scam, phishing and malware lists. We see the link; for privacy use
// CheckLinkPrivately.
func (c *Client) CheckLink(ctx context.Context, link string) (*LinkCheck, error) {
	if strings.TrimSpace(link) == "" {
		return nil, localError("missing_url", "Add the link to check.", "url")
	}
	out := &LinkCheck{}
	return out, c.do(ctx, "GET", "/v1/check", url.Values{"url": {link}}, nil, nil, out)
}

// CheckLinkPrivately gives the same answer as CheckLink, but we can't see what you check. The link's host and each
// parent domain are hashed here (SHA-256); only the first 5 hex characters of a hash are sent, with padding, and
// the answers are compared here.
func (c *Client) CheckLinkPrivately(ctx context.Context, link string) (*LinkCheck, error) {
	candidates := lookup.LinkCandidates(link)
	if len(candidates) == 0 {
		return nil, localError("invalid_url", "That isn't a link we can check.", "url")
	}
	ranges := map[string]*HashRange{}
	var last *HashRange
	var match *LinkMatch
	for _, name := range candidates {
		sum := sha256.Sum256([]byte(name))
		hash := hex.EncodeToString(sum[:])
		prefix := hash[:5]
		r, seen := ranges[prefix]
		if !seen {
			r = &HashRange{}
			if err := c.do(ctx, "GET", "/v1/check/range/"+prefix, nil, nil, map[string]string{"Privatize-Padding": "true"}, r); err != nil {
				return nil, err
			}
			ranges[prefix] = r
			last = r
		}
		for _, m := range r.Matches {
			if m.Suffix == hash[5:] && len(m.Lists) > 0 {
				kind := "domain"
				if name == candidates[0] {
					kind = "exact"
				}
				match = &LinkMatch{Name: name, Match: kind, Lists: m.Lists}
				break
			}
		}
		if match != nil {
			break
		}
	}
	out := &LinkCheck{Object: "link_check", Host: candidates[0], Verdict: "not_listed", Note: noteNotListed, Private: true,
		Stamp: last.Stamp, Response: last.Response}
	if match != nil {
		out.Verdict, out.Match, out.Note = "listed", match, noteListed
	}
	return out, nil
}

// GetCompany reads a company's profile: what it does, what it typically collects, its domains and SDKs.
func (c *Client) GetCompany(ctx context.Context, id string) (*Company, error) {
	if id == "" {
		return nil, localError("invalid_id", `Pass a company id, like "meta".`, "id")
	}
	out := &Company{}
	return out, c.do(ctx, "GET", "/v1/company/"+url.PathEscape(id), nil, nil, nil, out)
}

// ListCompaniesParams filter and page ListCompanies and Companies.
type ListCompaniesParams struct {
	Q             string
	Role          string
	Limit         int // 1–100, default 100
	StartingAfter string
}

// ListCompanies reads one page of companies. Companies walks every page for you.
func (c *Client) ListCompanies(ctx context.Context, params *ListCompaniesParams) (*CompanyList, error) {
	q := url.Values{}
	if params != nil {
		if params.Q != "" {
			q.Set("q", params.Q)
		}
		if params.Role != "" {
			q.Set("role", params.Role)
		}
		if params.Limit > 0 {
			q.Set("limit", strconv.Itoa(params.Limit))
		}
		if params.StartingAfter != "" {
			q.Set("starting_after", params.StartingAfter)
		}
	}
	out := &CompanyList{}
	return out, c.do(ctx, "GET", "/v1/companies", q, nil, nil, out)
}

// Companies yields every company that matches, page after page:
//
//	for co, err := range client.Companies(ctx, &privatize.ListCompaniesParams{Role: "ads"}) { … }
func (c *Client) Companies(ctx context.Context, params *ListCompaniesParams) iter.Seq2[CompanySummary, error] {
	return func(yield func(CompanySummary, error) bool) {
		p := ListCompaniesParams{}
		if params != nil {
			p = *params
		}
		for {
			page, err := c.ListCompanies(ctx, &p)
			if err != nil {
				yield(CompanySummary{}, err)
				return
			}
			for _, co := range page.Data {
				if !yield(co, nil) {
					return
				}
			}
			if !page.HasMore || len(page.Data) == 0 {
				return
			}
			p.StartingAfter = page.Data[len(page.Data)-1].ID
		}
	}
}

// Sdks reads the tracking SDKs by package name per ecosystem.
func (c *Client) Sdks(ctx context.Context) (*Sdks, error) {
	out := &Sdks{}
	return out, c.do(ctx, "GET", "/v1/sdks", nil, nil, nil, out)
}

// ListsVersion reads the versions of the weekly lists, the company map and the hourly link feed.
func (c *Client) ListsVersion(ctx context.Context) (*ListsVersion, error) {
	out := &ListsVersion{}
	return out, c.do(ctx, "GET", "/v1/lists/version", nil, nil, nil, out)
}

// ---------------------------------------------------------------------------------------------------------------

var retryStatus = map[int]bool{429: true, 500: true, 502: true, 503: true, 504: true}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any, headers map[string]string, out any) error {
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	for attempt := 0; ; attempt++ {
		canRetry := attempt < c.maxRetries
		status, respBody, header, err := c.attempt(ctx, method, u, payload, headers)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err() // the caller cancelled: don't retry
			}
			if canRetry {
				if serr := sleep(ctx, c.backoff(attempt)); serr != nil {
					return serr
				}
				continue
			}
			return err
		}
		if status >= 200 && status < 300 {
			if jerr := json.Unmarshal(respBody, out); jerr != nil {
				return &Error{Status: status, Code: "invalid_response", Title: "The API's answer wasn't the JSON we expected.",
					RequestID: header.Get("Privatize-Request-Id"), Raw: respBody, Err: jerr}
			}
			setResponse(out, responseInfo(status, header))
			return nil
		}
		e := ErrorFromResponse(status, respBody, header)
		_, hasRetryAfter := retryAfter(header, problemOf(respBody))
		if retryStatus[status] && canRetry && (!hasRetryAfter || e.RetryAfter <= c.maxRetryAfter) {
			wait := c.backoff(attempt)
			if hasRetryAfter {
				wait = e.RetryAfter
			}
			if serr := sleep(ctx, wait); serr != nil {
				return serr
			}
			continue
		}
		return e
	}
}

func (c *Client) attempt(ctx context.Context, method, u string, payload []byte, headers map[string]string) (int, []byte, http.Header, error) {
	actx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	var rd io.Reader
	if payload != nil {
		rd = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(actx, method, u, rd)
	if err != nil {
		return 0, nil, nil, &Error{Code: "invalid_request", Title: "The request couldn't be built.", Detail: err.Error(), Err: err}
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "privatize-go/"+Version)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v) // the same Idempotency-Key on every retry
	}
	res, err := c.httpClient.Do(req)
	if err == nil {
		var b []byte
		b, err = io.ReadAll(res.Body)
		res.Body.Close()
		if err == nil {
			return res.StatusCode, b, res.Header, nil
		}
	}
	if ctx.Err() == nil && errors.Is(actx.Err(), context.DeadlineExceeded) {
		return 0, nil, nil, &Error{Code: "timeout", Title: "The request timed out.",
			Detail: fmt.Sprintf("No answer within %s.", c.timeout), Err: err}
	}
	return 0, nil, nil, &Error{Code: "connection_error", Title: "Couldn't reach the Privatize API.", Detail: err.Error(), Err: err}
}

func (c *Client) backoff(attempt int) time.Duration {
	d := c.initialRetryDelay << attempt
	if d > c.maxRetryDelay || d <= 0 {
		d = c.maxRetryDelay
	}
	return time.Duration(float64(d) * (0.5 + mrand.Float64()*0.5)) // jitter, so many clients don't retry in step
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func problemOf(b []byte) Problem { var p Problem; _ = json.Unmarshal(b, &p); return p }

func headerInt(h http.Header, name string) (int, bool) {
	v := h.Get(name)
	if v == "" {
		return -1, h.Values(name) != nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return -1, true
	}
	return n, true
}

func responseInfo(status int, h http.Header) ResponseInfo {
	info := ResponseInfo{StatusCode: status, RequestID: h.Get("Privatize-Request-Id"), Header: h}
	l, ok1 := headerInt(h, "RateLimit-Limit")
	r, ok2 := headerInt(h, "RateLimit-Remaining")
	s, ok3 := headerInt(h, "RateLimit-Reset")
	if ok1 || ok2 || ok3 {
		info.RateLimit = &RateLimit{Limit: l, Remaining: r, Reset: s}
	}
	return info
}

func setResponse(out any, info ResponseInfo) {
	v := reflect.ValueOf(out)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		return
	}
	if f := v.Elem().FieldByName("Response"); f.IsValid() && f.CanSet() && f.Type() == reflect.TypeOf(info) {
		f.Set(reflect.ValueOf(info))
	}
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}
