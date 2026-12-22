// Package api talks to the Privatize API for the CLI Pro commands. It never sends log contents: only what a command
// needs (a 5-character hash prefix for a private link check, a company id, a licence key).
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/config"
	"github.com/theokayco/privatize/cli/internal/lookup"
)

// Client calls the API.
type Client struct {
	Base    string
	Key     string
	Version string
	HTTP    *http.Client
	MaxWait time.Duration // longest Retry-After to honour automatically
	Retries int
	sleep   func(time.Duration)
}

// New makes a client for the configured base URL.
func New(version, key string) *Client {
	return &Client{Base: config.APIBase(), Key: key, Version: version, HTTP: &http.Client{Timeout: 30 * time.Second},
		MaxWait: 30 * time.Second, Retries: 2}
}

// UserAgent is "privatize-cli/<version> (<os>)".
func (c *Client) UserAgent() string {
	return "privatize-cli/" + c.Version + " (" + runtime.GOOS + "; " + runtime.GOARCH + ")"
}

// Problem is an RFC 9457 error from the API.
type Problem struct {
	Type       string `json:"type"`
	Title      string `json:"title"`
	Status     int    `json:"status"`
	Detail     string `json:"detail"`
	Code       string `json:"code"`
	RequestID  string `json:"request_id"`
	RetryAfter int    `json:"retry_after"`
}

func (p *Problem) Error() string {
	s := p.Title
	if s == "" {
		s = http.StatusText(p.Status)
	}
	if p.Detail != "" {
		s += " " + p.Detail
	}
	return s
}

// NetError is a request that never got an answer.
type NetError struct {
	Base string
	Err  error
}

func (e *NetError) Error() string {
	var ue *url.Error
	if errors.As(e.Err, &ue) && ue.Timeout() {
		return "The Privatize API at " + e.Base + " didn't answer in time."
	}
	var op *net.OpError
	if errors.As(e.Err, &op) {
		return "Couldn't reach the Privatize API at " + e.Base + ". Check your connection."
	}
	return "Couldn't reach the Privatize API at " + e.Base + ": " + e.Err.Error()
}

func (e *NetError) Unwrap() error { return e.Err }

// Response is an answer with its body read.
type Response struct {
	Status    int
	Header    http.Header
	Body      []byte
	RequestID string
}

// Do sends a request and returns the answer. Errors (status >= 400) come back as *Problem; 429 and 503 with a short
// Retry-After are retried.
func (c *Client) Do(ctx context.Context, method, path string, body any, header map[string]string) (*Response, error) {
	var payload []byte
	if body != nil {
		payload, _ = json.Marshal(body)
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, c.Base+path, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", c.UserAgent())
		req.Header.Set("Accept", "application/json, application/problem+json, text/plain")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if c.Key != "" {
			req.Header.Set("Authorization", "Bearer "+c.Key)
		}
		for k, v := range header {
			req.Header.Set(k, v)
		}
		res, err := c.HTTP.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, &NetError{Base: c.Base, Err: err}
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, 256<<20))
		res.Body.Close()
		if err != nil {
			return nil, &NetError{Base: c.Base, Err: err}
		}
		r := &Response{Status: res.StatusCode, Header: res.Header, Body: b, RequestID: res.Header.Get("Privatize-Request-Id")}
		if res.StatusCode < 400 {
			return r, nil
		}
		p := problemFrom(r)
		if (res.StatusCode == 429 || res.StatusCode == 503) && attempt < c.Retries {
			if wait := retryAfter(res.Header, p); wait > 0 && wait <= c.MaxWait {
				if c.sleep != nil { // tests
					c.sleep(wait)
					continue
				}
				// A wait Ctrl-C or the caller's deadline can end.
				if dl, ok := ctx.Deadline(); ok && time.Until(dl) < wait {
					return r, p
				}
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(wait):
				}
				continue
			}
		}
		return r, p
	}
}

func problemFrom(r *Response) *Problem {
	p := &Problem{Status: r.Status}
	ct := r.Header.Get("Content-Type")
	if strings.Contains(ct, "json") {
		_ = json.Unmarshal(r.Body, p)
	}
	if p.Status == 0 {
		p.Status = r.Status
	}
	if p.Title == "" {
		p.Title = http.StatusText(r.Status) + "."
		if r.Status >= 500 {
			p.Title = "The Privatize API had a problem (" + strconv.Itoa(r.Status) + ")."
		}
	}
	if p.RequestID == "" {
		p.RequestID = r.RequestID
	}
	return p
}

// retryAfter reads Retry-After (seconds or a date), then RateLimit-Reset, then the body's retry_after.
func retryAfter(h http.Header, p *Problem) time.Duration {
	if v := h.Get("Retry-After"); v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return time.Duration(n) * time.Second
		}
		if t, err := http.ParseTime(v); err == nil {
			return time.Until(t)
		}
	}
	if v := h.Get("RateLimit-Reset"); v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return time.Duration(n) * time.Second
		}
	}
	if p != nil && p.RetryAfter > 0 {
		return time.Duration(p.RetryAfter) * time.Second
	}
	return 0
}

// JSON decodes an answer.
func (r *Response) JSON(v any) error {
	if err := json.Unmarshal(r.Body, v); err != nil {
		return fmt.Errorf("the API sent an answer this CLI doesn't understand (%d)", r.Status)
	}
	return nil
}

// ---------------------------------------------------------------------------------------------------------------
// Calls

// Checkout starts a CLI Pro purchase.
type Checkout struct {
	ClaimCode   string `json:"claim_code"`
	CheckoutURL string `json:"checkout_url"`
	Poll        string `json:"poll"`
	ExpiresIn   int    `json:"expires_in"`
}

// StartCheckout calls POST /v1/cli/checkout.
func (c *Client) StartCheckout(ctx context.Context, plan, email string) (*Checkout, error) {
	body := map[string]string{"plan": plan}
	if email != "" {
		body["email"] = email
	}
	r, err := c.Do(ctx, "POST", "/v1/cli/checkout", body, nil)
	if err != nil {
		return nil, err
	}
	var co Checkout
	if err := r.JSON(&co); err != nil {
		return nil, err
	}
	if co.ClaimCode == "" || co.CheckoutURL == "" {
		return nil, errors.New("the API didn't send a checkout link")
	}
	return &co, nil
}

// Claim is the answer to GET /v1/cli/claim/{code}.
type Claim struct {
	Status     string `json:"status"` // pending, confirm_email (paid; waiting for the emailed link), paid
	LicenseKey string `json:"license_key"`
	Plan       string `json:"plan"`
	Email      string `json:"email"` // where the confirmation link went
}

// ErrPending means the purchase isn't finished yet.
var ErrPending = errors.New("pending")

// PollClaim asks once whether the purchase finished: ErrPending while it hasn't, with the claim's status when the
// API sent one.
func (c *Client) PollClaim(ctx context.Context, code string) (*Claim, error) {
	r, err := c.Do(ctx, "GET", "/v1/cli/claim/"+url.PathEscape(code), nil, nil)
	if err != nil {
		return nil, err
	}
	var cl Claim
	if r.Status == http.StatusAccepted {
		_ = r.JSON(&cl)
		return &cl, ErrPending
	}
	if err := r.JSON(&cl); err != nil {
		return nil, err
	}
	if cl.LicenseKey == "" {
		return &cl, ErrPending
	}
	return &cl, nil
}

// WaitForClaim polls every interval until the key arrives, the context ends or the time is up. tick, if given, sees
// each pending answer (for example "confirm_email").
func (c *Client) WaitForClaim(ctx context.Context, code string, interval, timeout time.Duration, tick func(*Claim)) (*Claim, error) {
	deadline := time.Now().Add(timeout)
	for {
		cl, err := c.PollClaim(ctx, code)
		if err == nil {
			return cl, nil
		}
		if tick != nil && errors.Is(err, ErrPending) && cl != nil {
			tick(cl)
		}
		if !errors.Is(err, ErrPending) {
			var ne *NetError
			if !errors.As(err, &ne) { // keep waiting through a dropped connection
				return nil, err
			}
		}
		if time.Now().Add(interval).After(deadline) {
			return nil, context.DeadlineExceeded
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
	}
}

// Recover asks for a new licence key by email (POST /v1/cli/recover).
func (c *Client) Recover(ctx context.Context, email string) (string, error) {
	r, err := c.Do(ctx, "POST", "/v1/cli/recover", map[string]string{"email": email}, nil)
	if err != nil {
		return "", err
	}
	var out struct {
		Note string `json:"note"`
	}
	_ = r.JSON(&out)
	return out.Note, nil
}

// Login is a browser sign-in that's waiting (POST /v1/cli/login).
type Login struct {
	DeviceCode string `json:"device_code"` // secret: whoever holds it collects the key
	UserCode   string `json:"user_code"`   // shown in the terminal and the browser, so they can be compared
	URL        string `json:"verification_uri_complete"`
	AppURL     string `json:"app_uri"` // for the phone: opens the Privatize app, whose Pro includes CLI Pro
	ExpiresIn  int    `json:"expires_in"`
}

// StartLogin asks for a code. It sends only which system this is, never the computer's name.
func (c *Client) StartLogin(ctx context.Context) (*Login, error) {
	r, err := c.Do(ctx, "POST", "/v1/cli/login", map[string]string{"system": runtime.GOOS}, nil)
	if err != nil {
		return nil, err
	}
	var l Login
	if err := r.JSON(&l); err != nil {
		return nil, err
	}
	if l.DeviceCode == "" || l.UserCode == "" || l.URL == "" {
		return nil, errors.New("the API didn't send a sign-in code")
	}
	return &l, nil
}

// Connected is an approved sign-in: this computer's own key.
type Connected struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Email       string `json:"email"`    // empty when Pro in the app approved it: there's no email
	FromApp     bool   `json:"from_app"` // approved on a phone with Pro in the Privatize app
	CLIProUntil int64  `json:"cli_pro_until"`
}

// WaitForLogin polls until the sign-in is approved, turned down or expired.
func (c *Client) WaitForLogin(ctx context.Context, device string, interval, timeout time.Duration) (*Connected, error) {
	deadline := time.Now().Add(timeout)
	for {
		r, err := c.Do(ctx, "POST", "/v1/cli/login/poll", map[string]string{"device_code": device}, nil)
		var ne *NetError
		var p *Problem
		switch {
		case errors.As(err, &ne), errors.As(err, &p) && (p.Status >= 500 || p.Status == 429):
			// Keep waiting through a dropped connection or a brief server problem.
		case err != nil:
			return nil, err
		case err == nil && r.Status != http.StatusAccepted:
			var got Connected
			if err := r.JSON(&got); err != nil {
				return nil, err
			}
			if _, _, ok := config.KeyKind(got.Key); !ok {
				return nil, errors.New("the API didn't send a usable key")
			}
			return &got, nil
		}
		if time.Now().Add(interval).After(deadline) {
			return nil, context.DeadlineExceeded
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
	}
}

// Logout disconnects this computer: its key (the client's) stops working. Other computers aren't affected.
func (c *Client) Logout(ctx context.Context) error {
	_, err := c.Do(ctx, "POST", "/v1/cli/logout", nil, nil)
	return err
}

// Me describes the licence (GET /v1/cli/me).
type Me struct {
	Object      string `json:"object"`
	Email       string `json:"email"`
	ActiveUntil int64  `json:"active_until"`
	Type        string `json:"type"`
}

// Me calls GET /v1/cli/me.
func (c *Client) Me(ctx context.Context) (*Me, error) {
	r, err := c.Do(ctx, "GET", "/v1/cli/me", nil, nil)
	if err != nil {
		return nil, err
	}
	var m Me
	return &m, r.JSON(&m)
}

// Feed downloads the hourly scam feed (GET /v1/cli/feed): one domain a line.
func (c *Client) Feed(ctx context.Context) (domains []string, version string, err error) {
	r, err := c.Do(ctx, "GET", "/v1/cli/feed", nil, nil)
	if err != nil {
		return nil, "", err
	}
	seen := map[string]bool{}
	for _, l := range strings.Split(string(r.Body), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "!") {
			continue
		}
		h, ok := lookup.NormalizeHost(l)
		if !ok || seen[h] || !strings.Contains(h, ".") {
			continue
		}
		seen[h] = true
		domains = append(domains, h)
	}
	if len(domains) == 0 {
		return nil, "", errors.New("the feed came back empty")
	}
	return domains, r.Header.Get("Privatize-List-Version"), nil
}

// Company fetches a profile (GET /v1/company/{id}) as raw JSON fields.
func (c *Client) Company(ctx context.Context, id string) (map[string]any, error) {
	r, err := c.Do(ctx, "GET", "/v1/company/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	return m, r.JSON(&m)
}

// Snapshot downloads the offline snapshot (GET /v1/snapshot), gzip-compressed.
func (c *Client) Snapshot(ctx context.Context) ([]byte, error) {
	r, err := c.Do(ctx, "GET", "/v1/snapshot", nil, nil)
	if err != nil {
		return nil, err
	}
	return r.Body, nil
}

// ---------------------------------------------------------------------------------------------------------------
// Link checks

// LinkResult is the answer for one link.
type LinkResult struct {
	Link        string   `json:"link"`
	Host        string   `json:"host,omitempty"`
	Verdict     string   `json:"verdict"` // listed, not_listed, invalid
	Lists       []string `json:"lists"`
	Matched     string   `json:"matched,omitempty"`
	Method      string   `json:"method"` // range or plain
	Note        string   `json:"note,omitempty"`
	ListVersion string   `json:"list_version,omitempty"`
	UpdatedAt   string   `json:"updated_at,omitempty"`
	Sources     any      `json:"sources,omitempty"`
}

type rangeAnswer struct {
	Prefix  string `json:"prefix"`
	Matches []struct {
		Suffix string   `json:"suffix"`
		Lists  []string `json:"lists"`
	} `json:"matches"`
	ListVersion string `json:"list_version"`
	UpdatedAt   string `json:"updated_at"`
	Sources     any    `json:"sources"`
}

// CheckRange checks a link privately: it hashes the host and each parent domain with SHA-256, asks for every hash
// that starts with the same 5 characters (padded with decoys), and compares locally. The link never leaves.
func (c *Client) CheckRange(ctx context.Context, link string, cache RangeCache) (*LinkResult, error) {
	res := &LinkResult{Link: link, Verdict: "invalid", Lists: []string{}, Method: "range"}
	cands := lookup.LinkCandidates(link)
	if len(cands) == 0 {
		return res, nil
	}
	res.Host = cands[0]
	res.Verdict = "not_listed"
	for _, name := range cands {
		h := lookup.SHA256Hex(name)
		prefix := h[:5]
		ans := cache[prefix]
		if ans == nil {
			r, err := c.Do(ctx, "GET", "/v1/check/range/"+prefix, nil, map[string]string{"Privatize-Padding": "true"})
			if err != nil {
				return nil, err
			}
			ans = &rangeAnswer{}
			if err := r.JSON(ans); err != nil {
				return nil, err
			}
			cache[prefix] = ans
		}
		res.ListVersion, res.UpdatedAt, res.Sources = ans.ListVersion, ans.UpdatedAt, ans.Sources
		for _, m := range ans.Matches {
			if m.Suffix == h[5:] && len(m.Lists) > 0 {
				if res.Verdict != "listed" {
					res.Verdict, res.Matched = "listed", name
				}
				for _, l := range m.Lists {
					if !contains(res.Lists, l) {
						res.Lists = append(res.Lists, l)
					}
				}
			}
		}
	}
	res.Note = note(res.Verdict)
	return res, nil
}

// NewRangeCache makes a cache shared by several range checks in one run.
func NewRangeCache() RangeCache { return RangeCache{} }

// RangeCache keeps range answers by prefix.
type RangeCache map[string]*rangeAnswer

// CheckPlain sends the link itself (GET /v1/check?url=).
func (c *Client) CheckPlain(ctx context.Context, link string) (*LinkResult, error) {
	r, err := c.Do(ctx, "GET", "/v1/check?url="+url.QueryEscape(link), nil, nil)
	if err != nil {
		return nil, err
	}
	var a struct {
		Host    string `json:"host"`
		Verdict string `json:"verdict"`
		Match   *struct {
			Name  string   `json:"name"`
			Lists []string `json:"lists"`
		} `json:"match"`
		Note        string `json:"note"`
		ListVersion string `json:"list_version"`
		UpdatedAt   string `json:"updated_at"`
		Sources     any    `json:"sources"`
	}
	if err := r.JSON(&a); err != nil {
		return nil, err
	}
	res := &LinkResult{Link: link, Host: a.Host, Verdict: a.Verdict, Lists: []string{}, Method: "plain", Note: a.Note,
		ListVersion: a.ListVersion, UpdatedAt: a.UpdatedAt, Sources: a.Sources}
	if a.Match != nil {
		res.Matched = a.Match.Name
		res.Lists = append(res.Lists, a.Match.Lists...)
	}
	if res.Note == "" {
		res.Note = note(res.Verdict)
	}
	return res, nil
}

func note(verdict string) string {
	if verdict == "listed" {
		return "On a public scam, phishing or malware list. Lists can be wrong."
	}
	if verdict == "not_listed" {
		return "Not on our lists. That doesn't prove it's safe."
	}
	return ""
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
