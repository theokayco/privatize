package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/theokayco/privatize/cli/internal/lookup"
)

// fakeRange serves /v1/check/range like the API: every listed hash with the prefix, plus decoys.
func fakeRange(t *testing.T, listed map[string][]string, seen *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.URL.Path)
		if r.Header.Get("Privatize-Padding") != "true" {
			t.Errorf("no padding header")
		}
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "privatize-cli/") {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		prefix := strings.TrimPrefix(r.URL.Path, "/v1/check/range/")
		type m struct {
			Suffix string   `json:"suffix"`
			Lists  []string `json:"lists"`
		}
		out := []m{{Suffix: strings.Repeat("0", 59), Lists: []string{}}}
		for name, lists := range listed {
			if h := lookup.SHA256Hex(name); strings.HasPrefix(h, prefix) {
				out = append(out, m{h[5:], lists})
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"object": "hash_range", "prefix": prefix, "matches": out, "list_version": "feed-1"})
	}))
}

func TestRangeCheckSendsOnlyPrefixes(t *testing.T) {
	var seen []string
	srv := fakeRange(t, map[string][]string{"scam.test.privatize.app": {"scam"}}, &seen)
	defer srv.Close()
	c := New("test", "pvz_test_sk_x")
	c.Base = srv.URL
	cache := NewRangeCache()
	r, err := c.CheckRange(context.Background(), "https://login.scam.test.privatize.app/account?id=42", cache)
	if err != nil {
		t.Fatal(err)
	}
	if r.Verdict != "listed" || r.Matched != "scam.test.privatize.app" || r.Lists[0] != "scam" {
		t.Fatalf("%+v", r)
	}
	for _, p := range seen {
		if len(strings.TrimPrefix(p, "/v1/check/range/")) != 5 || strings.Contains(p, "scam") {
			t.Fatalf("sent more than a prefix: %s", p)
		}
	}
	if len(seen) != 4 { // login.scam.test.privatize.app and its 3 parents (fewer if prefixes collide)
		t.Logf("calls: %v", seen)
	}
	ok, err := c.CheckRange(context.Background(), "example.org", cache)
	if err != nil || ok.Verdict != "not_listed" || ok.Note == "" {
		t.Fatalf("%+v %v", ok, err)
	}
	bad, _ := c.CheckRange(context.Background(), "not a link", cache)
	if bad.Verdict != "invalid" {
		t.Fatalf("%+v", bad)
	}
}

func TestProblemAndRetry(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if r.URL.Path == "/v1/cli/checkout" {
			w.Header().Set("Content-Type", "application/problem+json")
			w.Header().Set("Privatize-Request-Id", "req_hdr")
			w.WriteHeader(503)
			w.Write([]byte(`{"type":"x#billing_unavailable","title":"CLI Pro prices aren't set up on this server.","status":503,"code":"billing_unavailable","request_id":"req_abc"}`))
			return
		}
		if n == 2 {
			w.Header().Set("Retry-After", "1")
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(429)
			w.Write([]byte(`{"title":"Too many requests.","status":429,"code":"rate_limited"}`))
			return
		}
		w.Write([]byte(`{"object":"cli_license","email":"a@example.com","active_until":1900000000,"type":"cli"}`))
	}))
	defer srv.Close()
	c := New("test", "")
	c.Base = srv.URL
	var slept time.Duration
	c.sleep = func(d time.Duration) { slept += d }

	_, err := c.StartCheckout(context.Background(), "monthly", "")
	p, ok := err.(*Problem)
	if !ok || p.Status != 503 || p.Code != "billing_unavailable" || p.RequestID != "req_abc" || !strings.Contains(p.Error(), "prices") {
		t.Fatalf("%#v", err)
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("503 without Retry-After shouldn't be retried")
	}
	me, err := c.Me(context.Background())
	if err != nil || me.Email != "a@example.com" || slept != time.Second {
		t.Fatalf("%+v %v slept %v", me, err, slept)
	}
}

func TestClaimPolling(t *testing.T) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&n, 1) < 3 {
			w.WriteHeader(202)
			w.Write([]byte(`{"status":"pending"}`))
			return
		}
		w.Write([]byte(`{"status":"paid","license_key":"pvz_cli_abc","plan":"yearly"}`))
	}))
	defer srv.Close()
	c := New("test", "")
	c.Base = srv.URL
	cl, err := c.WaitForClaim(context.Background(), "clm_x", time.Millisecond, time.Second, nil)
	if err != nil || cl.LicenseKey != "pvz_cli_abc" || cl.Plan != "yearly" {
		t.Fatalf("%+v %v", cl, err)
	}
	// 410: already collected
	gone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(410)
		w.Write([]byte(`{"title":"This licence key was already handed to a CLI.","detail":"Recover it by email.","status":410,"code":"claim_used"}`))
	}))
	defer gone.Close()
	c.Base = gone.URL
	if _, err := c.WaitForClaim(context.Background(), "clm_x", time.Millisecond, time.Second, nil); err == nil || err.(*Problem).Status != 410 {
		t.Fatalf("%v", err)
	}
	// time runs out
	pending := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(202) }))
	defer pending.Close()
	c.Base = pending.URL
	if _, err := c.WaitForClaim(context.Background(), "clm_x", 5*time.Millisecond, 20*time.Millisecond, nil); err != context.DeadlineExceeded {
		t.Fatalf("%v", err)
	}
}

func TestFeed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer pvz_cli_k" {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Privatize-List-Version", "2026-12-20T08")
		w.Write([]byte("# feed\nbad.example\nBAD.example\n\nworse.example.\nnot a host\n"))
	}))
	defer srv.Close()
	c := New("test", "pvz_cli_k")
	c.Base = srv.URL
	d, v, err := c.Feed(context.Background())
	if err != nil || v != "2026-12-20T08" || strings.Join(d, ",") != "bad.example,worse.example" {
		t.Fatalf("%v %q %v", d, v, err)
	}
}

func TestNetError(t *testing.T) {
	c := New("test", "")
	c.Base = "http://127.0.0.1:1"
	_, err := c.Me(context.Background())
	if _, ok := err.(*NetError); !ok || !strings.Contains(err.Error(), "Couldn't reach") {
		t.Fatalf("%v", err)
	}
}

// A Retry-After wait ends with the caller's deadline or Ctrl-C, not 5 s later.
func TestRetryWaitEndsWithContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "5")
		w.WriteHeader(503)
	}))
	defer srv.Close()
	c := New("test", "k")
	c.Base = srv.URL
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	c.Me(ctx)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("waited %v past a 300 ms deadline", d)
	}
}
