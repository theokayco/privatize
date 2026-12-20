package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/theokayco/privatize/cli/internal/lookup"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func newApp(t *testing.T, stdin string) (*App, *syncBuf, *syncBuf) {
	t.Helper()
	t.Setenv("PRIVATIZE_CONFIG_DIR", t.TempDir())
	t.Setenv("PRIVATIZE_API_KEY", "")
	t.Setenv("PRIVATIZE_API_BASE", "http://127.0.0.1:1")
	out, errb := &syncBuf{}, &syncBuf{}
	return &App{Out: out, Err: errb, In: strings.NewReader(stdin), Now: func() time.Time { return time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local) },
		PollInterval: time.Millisecond, PollTimeout: 50 * time.Millisecond, OpenURL: func(string) error { return nil }}, out, errb
}

func td(p ...string) string { return filepath.Join(append([]string{"..", "..", "testdata"}, p...)...) }

func TestWho(t *testing.T) {
	a, out, _ := newApp(t, "")
	if code := a.Run([]string{"who", "graph.facebook.com", "api.stripe.com", "not a host"}); code != 0 {
		t.Fatal(code)
	}
	s := out.String()
	for _, want := range []string{"Meta", "Social network", "data collector", "service, not a data collector", "not an address", "read offline"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if strings.Contains(strings.ToLower(s), "tracker") {
		t.Error("user-facing text says trackers")
	}
	a, out, _ = newApp(t, "ad.doubleclick.net\nexample.org captive.apple.com\n")
	if code := a.Run([]string{"who", "--json"}); code != 0 {
		t.Fatal(code)
	}
	var j struct {
		Data        []map[string]any `json:"data"`
		ListVersion string           `json:"list_version"`
	}
	if err := json.Unmarshal([]byte(out.String()), &j); err != nil || len(j.Data) != 3 || j.ListVersion == "" {
		t.Fatalf("%v %s", err, out)
	}
	if j.Data[0]["kind"] != "data_collector" || j.Data[2]["kind"] != "protected" {
		t.Fatalf("%v", j.Data)
	}
}

func TestScanAndReport(t *testing.T) {
	a, out, _ := newApp(t, "")
	if code := a.Run([]string{"scan", td("logs", "pihole.log"), "--top", "2"}); code != 0 {
		t.Fatal(code)
	}
	s := out.String()
	for _, want := range []string{"4 tracking requests to 3 data collectors", "Meta", "By device", "192.168.1.20", "Showing the top 2 of 3"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	dir := t.TempDir()
	a, out, _ = newApp(t, "")
	html, csvf := filepath.Join(dir, "r.html"), filepath.Join(dir, "r.csv")
	if code := a.Run([]string{"report", td("logs", "querylog.json"), "--html", html, "--csv", csvf}); code != 0 {
		t.Fatal(code, out)
	}
	b, _ := os.ReadFile(html)
	if !bytes.Contains(b, []byte("Name the companies your house talks to.")) || !bytes.Contains(b, []byte("Amazon Ads")) {
		t.Fatal("html")
	}
	c, _ := os.ReadFile(csvf)
	if !bytes.HasPrefix(c, []byte("rank,company_id")) {
		t.Fatal(string(c))
	}
	a, _, errb := newApp(t, "")
	if code := a.Run([]string{"report", td("logs", "pihole.log")}); code != ExitUsage || !strings.Contains(errb.String(), "--html") {
		t.Fatal(code, errb)
	}
	a, _, errb = newApp(t, "")
	if code := a.Run([]string{"scan", "no-such.log"}); code != ExitInput {
		t.Fatal(code, errb)
	}
	a, _, _ = newApp(t, "")
	if code := a.Run([]string{"scan", td("logs", "pihole.log"), "--since", "soon"}); code != ExitUsage {
		t.Fatal(code)
	}
}

func TestAuditFailOn(t *testing.T) {
	a, out, _ := newApp(t, "")
	if code := a.Run([]string{"audit", td("audit", "flutter"), "--fail-on", "data_collectors"}); code != ExitFound {
		t.Fatal(code)
	}
	if !strings.Contains(out.String(), "AppsFlyer SDK") || !strings.Contains(out.String(), "App Privacy label") {
		t.Fatal(out)
	}
	a, _, _ = newApp(t, "")
	if code := a.Run([]string{"audit", t.TempDir(), "--fail-on", "data_collectors"}); code != 0 {
		t.Fatal(code)
	}
	a, out, _ = newApp(t, "")
	if code := a.Run([]string{"audit", td("audit", "node"), "--json"}); code != 0 {
		t.Fatal(code)
	}
	var rep map[string]any
	if json.Unmarshal([]byte(out.String()), &rep) != nil || rep["object"] != "audit" {
		t.Fatal(out)
	}
}

func problemServer(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(503)
		w.Write([]byte(`{"title":"CLI Pro prices aren't set up on this server.","status":503,"code":"billing_unavailable","request_id":"req_123"}`))
	}))
}

func TestUpgradeErrorReadsWell(t *testing.T) {
	srv := problemServer(t)
	defer srv.Close()
	a, _, errb := newApp(t, "")
	t.Setenv("PRIVATIZE_API_BASE", srv.URL)
	if code := a.Run([]string{"upgrade"}); code != ExitNetwork {
		t.Fatal(code)
	}
	e := errb.String()
	if !strings.Contains(e, "Couldn't start checkout.") || !strings.Contains(e, "prices aren't set up") || !strings.Contains(e, "req_123") {
		t.Fatal(e)
	}
}

func TestUpgradeSavesKey(t *testing.T) {
	var polls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/cli/checkout":
			w.Write([]byte(`{"claim_code":"clm_abcdefghijklmnopqrstuvwx","checkout_url":"https://checkout.example/c/1"}`))
		default:
			polls++
			if polls < 2 {
				w.WriteHeader(202)
				return
			}
			if polls < 4 { // paid, waiting for the emailed link: said once
				w.WriteHeader(202)
				w.Write([]byte(`{"status":"confirm_email","email":"me@example.com"}`))
				return
			}
			w.Write([]byte(`{"status":"paid","license_key":"pvz_cli_x","plan":"monthly"}`))
		}
	}))
	defer srv.Close()
	a, out, _ := newApp(t, "")
	t.Setenv("PRIVATIZE_API_BASE", srv.URL)
	opened := ""
	a.OpenURL = func(u string) error { opened = u; return nil }
	if code := a.Run([]string{"upgrade"}); code != 0 {
		t.Fatal(code, out)
	}
	if n := strings.Count(out.String(), "open the link we've emailed to me@example.com"); n != 1 {
		t.Fatalf("confirmation step said %d times: %s", n, out)
	}
	if opened != "https://checkout.example/c/1" || !strings.Contains(out.String(), "Welcome to CLI Pro.") {
		t.Fatal(opened, out)
	}
	b, _ := os.ReadFile(filepath.Join(os.Getenv("PRIVATIZE_CONFIG_DIR"), "config.json"))
	if !bytes.Contains(b, []byte("pvz_cli_x")) {
		t.Fatal(string(b))
	}
}

func TestCheck(t *testing.T) {
	a, _, errb := newApp(t, "")
	if code := a.Run([]string{"check", "example.com"}); code != ExitNeedsPro || !strings.Contains(errb.String(), "privatize upgrade") {
		t.Fatal(code, errb)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prefix := strings.TrimPrefix(r.URL.Path, "/v1/check/range/")
		h := lookup.SHA256Hex("scam.test.privatize.app")
		matches := []map[string]any{}
		if strings.HasPrefix(h, prefix) {
			matches = append(matches, map[string]any{"suffix": h[5:], "lists": []string{"scam"}})
		}
		json.NewEncoder(w).Encode(map[string]any{"matches": matches, "list_version": "feed-1"})
	}))
	defer srv.Close()
	a, out, _ := newApp(t, "")
	t.Setenv("PRIVATIZE_API_BASE", srv.URL)
	t.Setenv("PRIVATIZE_API_KEY", "pvz_test_sk_whatever")
	if code := a.Run([]string{"check", "https://scam.test.privatize.app/x", "example.org"}); code != ExitFound {
		t.Fatal(code, out)
	}
	if !strings.Contains(out.String(), "Listed") || !strings.Contains(out.String(), "never left this computer") {
		t.Fatal(out)
	}
}

func TestSync(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Privatize-List-Version", "v9")
		w.Write([]byte("bad.example\nworse.example\n"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	for _, kind := range []string{"pihole", "adguard"} {
		a, out, _ := newApp(t, "")
		t.Setenv("PRIVATIZE_API_BASE", srv.URL)
		t.Setenv("PRIVATIZE_API_KEY", "pvz_cli_whatever")
		file := filepath.Join(dir, kind+".txt")
		if code := a.Run([]string{"sync", "--" + kind, "--out", file}); code != 0 {
			t.Fatal(code, out)
		}
		b, _ := os.ReadFile(file)
		want := "bad.example\n"
		if kind == "adguard" {
			want = "||bad.example^\n"
		}
		if !strings.Contains(string(b), want) || !strings.Contains(string(b), "GPL-3.0") || !strings.Contains(out.String(), "every hour") {
			t.Fatalf("%s\n%s", b, out)
		}
	}
	a, _, _ := newApp(t, "")
	if code := a.Run([]string{"sync"}); code != ExitUsage {
		t.Fatal(code)
	}
}

func TestLoginAndUsage(t *testing.T) {
	a, _, errb := newApp(t, "")
	if code := a.Run([]string{"login", "pvz_cli_nope"}); code != ExitUsage || !strings.Contains(errb.String(), "isn't a Privatize licence key") {
		t.Fatal(code, errb)
	}
	a, _, errb = newApp(t, "")
	if code := a.Run([]string{"login", "pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01"}); code != ExitUsage || !strings.Contains(errb.String(), "PRIVATIZE_API_KEY") {
		t.Fatal(code, errb)
	}
	a, _, errb = newApp(t, "")
	if code := a.Run([]string{"scna"}); code != ExitUsage || !strings.Contains(errb.String(), "privatize scan") {
		t.Fatal(code, errb)
	}
	a, out, _ := newApp(t, "")
	if code := a.Run([]string{"check", "--help"}); code != 0 || !strings.Contains(out.String(), "We can't see what you check.") {
		t.Fatal(code, out)
	}
	a, out, _ = newApp(t, "")
	if code := a.Run([]string{"version"}); code != 0 || !strings.Contains(out.String(), "Data: list ") {
		t.Fatal(out)
	}
	a, out, _ = newApp(t, "")
	if code := a.Run([]string{"company", "appsflyer", "--offline"}); code != 0 || !strings.Contains(out.String(), "Ad tracking") || !strings.Contains(out.String(), "AppsFlyer SDK") {
		t.Fatal(out)
	}
	a, out, _ = newApp(t, "")
	if code := a.Run([]string{"status"}); code != 0 || !strings.Contains(out.String(), "privatize upgrade") {
		t.Fatal(out)
	}
}

func TestWatch(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "pihole.log")
	os.WriteFile(log, []byte("Dec 20 08:01:02 dnsmasq[1]: query[A] graph.facebook.com from 192.168.1.20\n"), 0o644)
	a, out, _ := newApp(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	a.ctx = ctx
	done := make(chan int)
	go func() { done <- a.Run([]string{"watch", log, "--interval", "10ms"}) }()
	waitFor(t, out, "1 data collector known")
	f, _ := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("Dec 20 08:02:00 dnsmasq[1]: query[A] graph.facebook.com from 192.168.1.20\n")
	f.WriteString("Dec 20 08:02:01 dnsmasq[1]: query[A] t.appsflyer.com from 192.168.1.20\n")
	f.WriteString("Dec 20 08:02:02 dnsmasq[1]: query[A] launches.appsf") // half a line
	f.Close()
	waitFor(t, out, "New data collector: AppsFlyer")
	cancel()
	<-done
	if strings.Count(out.String(), "New data collector") != 1 {
		t.Fatalf("Meta was known already; AppsFlyer once:\n%s", out)
	}
}

func waitFor(t *testing.T, b *syncBuf, s string) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if strings.Contains(b.String(), s) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("never saw %q in\n%s", s, b)
}
