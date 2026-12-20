package privatize

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Unit tests against a local mock of the API. Run: go test ./...

type logged struct {
	Method, Path string
	Query        url.Values
	Header       http.Header
	Body         string
}

type step struct {
	status  int
	body    string
	headers map[string]string
	drop    bool
}

type mock struct {
	t       *testing.T
	srv     *httptest.Server
	mu      sync.Mutex
	log     []logged
	script  map[string][]step
	padTrap string
}

var listed = map[string][]string{"scam.example.com": {"scam"}, "phish.example.org": {"phishing"}}

const stamp = `"list_version":"2026-12-14","updated_at":"2026-12-20T14:00:00Z","sources":[{"name":"Test"}]`

func sha(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func problem(status int, code string, extra string) string {
	return fmt.Sprintf(`{"type":"https://developer.example/docs/errors#%s","title":"Title for %s.","status":%d,"code":"%s","detail":"Detail.","request_id":"req_p%d"%s}`,
		code, code, status, code, status, extra)
}

func newMock(t *testing.T) *mock {
	m := &mock{t: t, script: map[string][]step{}}
	m.srv = httptest.NewServer(http.HandlerFunc(m.serve))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mock) requests() []logged {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]logged(nil), m.log...)
}
func (m *mock) reset() {
	m.mu.Lock()
	m.log = nil
	m.script = map[string][]step{}
	m.padTrap = ""
	m.mu.Unlock()
}

func (m *mock) client(opts ...Option) *Client {
	all := append([]Option{WithBaseURL(m.srv.URL), WithInitialRetryDelay(5 * time.Millisecond),
		WithHTTPClient(&http.Client{Transport: &http.Transport{DisableKeepAlives: true}})}, opts...)
	c, err := NewClient("pvz_test_sk_unit", all...)
	if err != nil {
		m.t.Fatal(err)
	}
	return c
}

func (m *mock) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	m.mu.Lock()
	m.log = append(m.log, logged{r.Method, r.URL.Path, r.URL.Query(), r.Header.Clone(), string(body)})
	n := len(m.log)
	var s *step
	if q := m.script[r.URL.Path]; len(q) > 0 {
		s = &q[0]
		m.script[r.URL.Path] = q[1:]
	}
	trap := m.padTrap
	m.mu.Unlock()

	send := func(status int, b string, headers map[string]string) {
		ct := "application/json"
		if status >= 400 {
			ct = "application/problem+json"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Privatize-Request-Id", "req_"+strconv.Itoa(n))
		w.Header().Set("RateLimit-Limit", "100")
		w.Header().Set("RateLimit-Remaining", "99")
		w.Header().Set("RateLimit-Reset", "42")
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		io.WriteString(w, b)
	}
	if s != nil {
		if s.drop {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
			return
		}
		send(s.status, s.body, s.headers)
		return
	}
	p := r.URL.Path
	switch {
	case strings.HasPrefix(p, "/v1/domain/"):
		host := strings.TrimPrefix(p, "/v1/domain/")
		send(200, fmt.Sprintf(`{"object":"domain","host":%q,"data_collector":true,"kind":"data_collector","lists":["data_collectors"],"match":{"list":"data_collectors","name":%q,"match":"exact"},"company":{"id":"meta","name":"Meta","parent":null,"role":"social","role_label":"Social network","risk":"high","rated":true,"url":"/v1/company/meta"},%s}`, host, host, stamp), nil)
	case p == "/v1/domains":
		var in struct{ Domains []string }
		json.Unmarshal(body, &in)
		data := []string{}
		for _, d := range in.Domains {
			data = append(data, fmt.Sprintf(`{"host":%q,"kind":"unlisted"}`, d))
		}
		send(200, fmt.Sprintf(`{"object":"list","count":%d,"counted":%d,"data":[%s],%s}`, len(data), len(data), strings.Join(data, ","), stamp), nil)
	case strings.HasPrefix(p, "/v1/check/range/"):
		prefix := strings.TrimPrefix(p, "/v1/check/range/")
		matches := []RangeMatch{}
		for name, lists := range listed {
			if h := sha(name); strings.HasPrefix(h, prefix) {
				matches = append(matches, RangeMatch{Suffix: h[5:], Lists: lists})
			}
		}
		matches = append(matches, RangeMatch{Suffix: strings.Repeat("0", 59), Lists: []string{}}) // padding
		if trap != "" {
			matches = append(matches, RangeMatch{Suffix: sha(trap)[5:], Lists: []string{}}) // padding equal to a real hash: ignored
		}
		mb, _ := json.Marshal(matches)
		send(200, fmt.Sprintf(`{"object":"hash_range","prefix":%q,"hash":"sha256","padded":true,"count":%d,"matches":%s,%s}`, prefix, len(matches), mb, stamp), nil)
	case p == "/v1/companies":
		ids := []string{"a", "b", "c", "d", "e"}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit == 0 {
			limit = 100
		}
		start := 0
		if after := r.URL.Query().Get("starting_after"); after != "" {
			for i, id := range ids {
				if id == after {
					start = i + 1
				}
			}
		}
		end := min(len(ids), start+limit)
		data := []string{}
		for _, id := range ids[start:end] {
			data = append(data, fmt.Sprintf(`{"id":%q,"name":%q,"parent":null,"role":"ads","role_label":"Ad network","risk":"high","rated":true,"url":"/v1/company/%s"}`, id, strings.ToUpper(id), id))
		}
		send(200, fmt.Sprintf(`{"object":"list","data":[%s],"has_more":%t,%s}`, strings.Join(data, ","), end < len(ids), stamp), nil)
	case p == "/v1/check":
		send(200, fmt.Sprintf(`{"object":"link_check","host":%q,"verdict":"not_listed","match":null,"note":"n",%s}`, r.URL.Query().Get("url"), stamp), nil)
	default:
		send(404, problem(404, "not_found", ""), nil)
	}
}

func asError(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("want *privatize.Error, got %T %v", err, err)
	}
	return e
}

var ctx = context.Background()

func TestHeadersRequestIDAndRateLimit(t *testing.T) {
	m := newMock(t)
	c := m.client()
	d, err := c.LookupDomain(ctx, "graph.facebook.com")
	if err != nil {
		t.Fatal(err)
	}
	if d.Company.Name != "Meta" || d.ListVersion != "2026-12-14" || d.Response.RequestID != "req_1" {
		t.Fatalf("unexpected %+v", d)
	}
	if *d.Response.RateLimit != (RateLimit{100, 99, 42}) {
		t.Fatalf("rate limit %+v", d.Response.RateLimit)
	}
	h := m.requests()[0].Header
	if h.Get("Authorization") != "Bearer pvz_test_sk_unit" || h.Get("User-Agent") != "privatize-go/"+Version {
		t.Fatalf("headers %v", h)
	}
	if !c.TestMode() {
		t.Fatal("pvz_test_ keys are test mode")
	}
}

func TestNeedsAKey(t *testing.T) {
	t.Setenv("PRIVATIZE_API_KEY", "")
	os.Unsetenv("PRIVATIZE_API_KEY")
	_, err := NewClient("")
	if !IsInvalidKey(err) {
		t.Fatalf("want missing_key, got %v", err)
	}
}

func TestProblemBecomesError(t *testing.T) {
	m := newMock(t)
	m.script["/v1/domain/x.com"] = []step{{status: 402, body: problem(402, "insufficient_credit", "")}}
	_, err := m.client().LookupDomain(ctx, "x.com")
	e := asError(t, err)
	if e.Status != 402 || e.Code != "insufficient_credit" || e.Title != "Title for insufficient_credit." || e.Detail != "Detail." ||
		e.RequestID != "req_p402" || e.DocURL != "https://developer.example/docs/errors#insufficient_credit" {
		t.Fatalf("fields %+v", e)
	}
	if !IsInsufficientCredit(err) || IsRateLimited(err) || !e.IsInsufficientCredit() {
		t.Fatal("helpers")
	}
	if len(m.requests()) != 1 {
		t.Fatal("4xx other than 429 is never retried")
	}
}

func TestInvalidKeyNotRetried(t *testing.T) {
	m := newMock(t)
	m.script["/v1/domain/x.com"] = []step{{status: 401, body: problem(401, "invalid_key", "")}}
	_, err := m.client().LookupDomain(ctx, "x.com")
	if !IsInvalidKey(err) || len(m.requests()) != 1 {
		t.Fatalf("%v, %d requests", err, len(m.requests()))
	}
}

func TestNonJSONBody(t *testing.T) {
	m := newMock(t)
	m.script["/v1/domain/x.com"] = []step{{status: 502, body: "<html>", headers: map[string]string{"Content-Type": "text/html"}}}
	_, err := m.client(WithMaxRetries(0)).LookupDomain(ctx, "x.com")
	if e := asError(t, err); e.Code != "http_502" || e.Status != 502 {
		t.Fatalf("%+v", e)
	}
}

func TestRetries5xxThenSucceeds(t *testing.T) {
	m := newMock(t)
	for _, s := range []int{500, 502, 503, 504} {
		m.script["/v1/domain/x.com"] = append(m.script["/v1/domain/x.com"], step{status: s, body: problem(s, "internal_error", "")})
	}
	d, err := m.client(WithMaxRetries(4)).LookupDomain(ctx, "x.com")
	if err != nil || d.Host != "x.com" || len(m.requests()) != 5 {
		t.Fatalf("%v %d", err, len(m.requests()))
	}
}

func TestGivesUpAfterMaxRetries(t *testing.T) {
	m := newMock(t)
	for i := 0; i < 4; i++ {
		m.script["/v1/domain/x.com"] = append(m.script["/v1/domain/x.com"], step{status: 503, body: problem(503, "unavailable", "")})
	}
	_, err := m.client(WithMaxRetries(2)).LookupDomain(ctx, "x.com")
	if asError(t, err).Status != 503 || len(m.requests()) != 3 {
		t.Fatalf("%v %d", err, len(m.requests()))
	}
}

func TestRetryAfterBodyAndHeader(t *testing.T) {
	m := newMock(t)
	m.script["/v1/domain/x.com"] = []step{
		{status: 429, body: problem(429, "rate_limited", `,"retry_after":0.3`)},
		{status: 429, body: problem(429, "rate_limited", ""), headers: map[string]string{"Retry-After": "1"}},
	}
	t0 := time.Now()
	if _, err := m.client(WithInitialRetryDelay(time.Millisecond)).LookupDomain(ctx, "x.com"); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(t0); waited < 1250*time.Millisecond || len(m.requests()) != 3 {
		t.Fatalf("waited %s, %d requests", waited, len(m.requests()))
	}
}

func TestRetryAfterHTTPDate(t *testing.T) {
	h := http.Header{"Retry-After": {time.Now().Add(3 * time.Second).UTC().Format(http.TimeFormat)}}
	d, ok := retryAfter(h, Problem{})
	if !ok || d < time.Second || d > 3*time.Second {
		t.Fatalf("got %s", d)
	}
}

func TestRateLimitErrorKeepsRetryAfter(t *testing.T) {
	m := newMock(t)
	m.script["/v1/domain/x.com"] = []step{{status: 429, body: problem(429, "rate_limited", `,"retry_after":60`)}}
	_, err := m.client(WithMaxRetries(0)).LookupDomain(ctx, "x.com")
	if e := asError(t, err); !e.IsRateLimited() || e.RetryAfter != 60*time.Second {
		t.Fatalf("%+v", e)
	}
}

func TestRetryAfterTooLongGivesUp(t *testing.T) {
	m := newMock(t)
	m.script["/v1/domain/x.com"] = []step{{status: 429, body: problem(429, "rate_limited", `,"retry_after":600`)}}
	_, err := m.client().LookupDomain(ctx, "x.com")
	if !IsRateLimited(err) || len(m.requests()) != 1 {
		t.Fatalf("%v %d", err, len(m.requests()))
	}
}

func TestNetworkErrorsRetried(t *testing.T) {
	m := newMock(t)
	m.script["/v1/domain/x.com"] = []step{{drop: true}, {drop: true}}
	d, err := m.client().LookupDomain(ctx, "x.com")
	if err != nil || d.Host != "x.com" || len(m.requests()) != 3 {
		t.Fatalf("%v %d", err, len(m.requests()))
	}
}

func TestNetworkErrorsPersist(t *testing.T) {
	c, _ := NewClient("pvz_test_sk_unit", WithBaseURL("http://127.0.0.1:1"), WithMaxRetries(1), WithInitialRetryDelay(time.Millisecond))
	_, err := c.LookupDomain(ctx, "x.com")
	if e := asError(t, err); e.Code != "connection_error" || e.Status != 0 || e.Unwrap() == nil {
		t.Fatalf("%+v", e)
	}
}

func TestTimeout(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer slow.Close()
	c, _ := NewClient("pvz_test_sk_unit", WithBaseURL(slow.URL), WithMaxRetries(0), WithTimeout(100*time.Millisecond))
	_, err := c.LookupDomain(ctx, "x.com")
	if asError(t, err).Code != "timeout" {
		t.Fatalf("%v", err)
	}
}

func TestCallerCancelIsNotRetried(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer slow.Close()
	c, _ := NewClient("pvz_test_sk_unit", WithBaseURL(slow.URL))
	cctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := c.LookupDomain(cctx, "x.com"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%v", err)
	}
}

func TestIdempotencyKeyReused(t *testing.T) {
	m := newMock(t)
	m.script["/v1/domains"] = []step{{status: 500, body: problem(500, "internal_error", "")}, {drop: true}}
	c := m.client()
	r, err := c.LookupDomains(ctx, []string{"a.com", "b.com"}, nil)
	if err != nil || r.Count != 2 {
		t.Fatal(err)
	}
	reqs := m.requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests", len(reqs))
	}
	key := reqs[0].Header.Get("Idempotency-Key")
	if len(key) < 16 {
		t.Fatalf("key %q", key)
	}
	for _, q := range reqs {
		if q.Header.Get("Idempotency-Key") != key {
			t.Fatal("the same key on every attempt")
		}
	}
	if reqs[0].Body != `{"domains":["a.com","b.com"]}` {
		t.Fatalf("body %s", reqs[0].Body)
	}
	c.LookupDomains(ctx, []string{"a.com"}, &LookupDomainsParams{IdempotencyKey: "mine-1"})
	if got := m.requests()[3].Header.Get("Idempotency-Key"); got != "mine-1" {
		t.Fatalf("got %q", got)
	}
}

func TestBatchCheckedBeforeSending(t *testing.T) {
	m := newMock(t)
	c := m.client()
	if _, err := c.LookupDomains(ctx, nil, nil); asError(t, err).Code != "missing_domains" {
		t.Fatal(err)
	}
	big := make([]string, 1001)
	if _, err := c.LookupDomains(ctx, big, nil); asError(t, err).Code != "too_many_domains" || asError(t, err).Status != 0 {
		t.Fatal(err)
	}
	if len(m.requests()) != 0 {
		t.Fatal("nothing sent")
	}
}

func TestCheckLinkPrivatelyParentDomain(t *testing.T) {
	m := newMock(t)
	r, err := m.client().CheckLinkPrivately(ctx, "https://login.a.scam.example.com/pay?x=1")
	if err != nil {
		t.Fatal(err)
	}
	want := &LinkMatch{Name: "scam.example.com", Match: "domain", Lists: []string{"scam"}}
	if r.Host != "login.a.scam.example.com" || r.Verdict != "listed" || !reflect.DeepEqual(r.Match, want) || r.Object != "link_check" ||
		r.ListVersion != "2026-12-14" || r.Response.RequestID == "" || !r.Private {
		t.Fatalf("%+v", r)
	}
	reqs := m.requests()
	for _, q := range reqs {
		if !strings.HasPrefix(q.Path, "/v1/check/range/") || len(q.Path) != len("/v1/check/range/")+5 {
			t.Fatalf("path %s", q.Path)
		}
		if q.Header.Get("Privatize-Padding") != "true" {
			t.Fatal("padding header")
		}
		dump := fmt.Sprintf("%v %v %v %s", q.Path, q.Query, q.Header, q.Body)
		if strings.Contains(dump, "example.com") {
			t.Fatal("the link never leaves this machine")
		}
	}
	if len(reqs) != 3 {
		t.Fatalf("stops at the first listed name: %d requests", len(reqs))
	}
}

func TestCheckLinkPrivatelyExactCleanAndPadding(t *testing.T) {
	m := newMock(t)
	c := m.client()
	exact, err := c.CheckLinkPrivately(ctx, "phish.example.org")
	if err != nil || !reflect.DeepEqual(exact.Match, &LinkMatch{Name: "phish.example.org", Match: "exact", Lists: []string{"phishing"}}) {
		t.Fatalf("%+v %v", exact, err)
	}
	m.reset()
	m.padTrap = "clean.example.net"
	clean, err := c.CheckLinkPrivately(ctx, "https://clean.example.net/")
	if err != nil || clean.Verdict != "not_listed" || clean.Match != nil || len(m.requests()) != 2 {
		t.Fatalf("%+v %v %d", clean, err, len(m.requests()))
	}
	if _, err := c.CheckLinkPrivately(ctx, "not a link"); asError(t, err).Code != "invalid_url" {
		t.Fatal(err)
	}
}

func TestPagination(t *testing.T) {
	m := newMock(t)
	c := m.client()
	page, err := c.ListCompanies(ctx, &ListCompaniesParams{Limit: 2, Role: "ads"})
	if err != nil || len(page.Data) != 2 || page.Data[0].ID != "a" || !page.HasMore || m.requests()[0].Query.Get("role") != "ads" {
		t.Fatalf("%+v %v", page, err)
	}
	m.reset()
	ids := []string{}
	for co, err := range c.Companies(ctx, &ListCompaniesParams{Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, co.ID)
	}
	if strings.Join(ids, "") != "abcde" {
		t.Fatalf("ids %v", ids)
	}
	after := []string{}
	for _, q := range m.requests() {
		after = append(after, q.Query.Get("starting_after"))
	}
	if !reflect.DeepEqual(after, []string{"", "b", "d"}) {
		t.Fatalf("starting_after %v", after)
	}
	n := 0
	for range c.Companies(ctx, &ListCompaniesParams{Limit: 2}) {
		if n++; n == 3 {
			break
		}
	}
}

func TestCheckLinkSendsQuery(t *testing.T) {
	m := newMock(t)
	r, err := m.client().CheckLink(ctx, "https://example.com/a b")
	if err != nil || r.Verdict != "not_listed" || m.requests()[0].Query.Get("url") != "https://example.com/a b" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestSDKUnmarshal(t *testing.T) {
	var s Sdks
	if err := json.Unmarshal([]byte(`{"sdks":[{"id":"meta-sdk","company":"meta","name":"Meta SDK","npm":["react-native-fbsdk-next"],"gradle":["com.facebook.android:facebook-android-sdk"]}],`+stamp+`}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.SDKs[0].ID != "meta-sdk" || s.SDKs[0].Packages["npm"][0] != "react-native-fbsdk-next" || len(s.SDKs[0].Packages) != 2 {
		t.Fatalf("%+v", s.SDKs[0])
	}
}
