package filter

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestAllowed(t *testing.T) {
	AllowedFile = filepath.Join(t.TempDir(), "allowed.json")
	defer func() { AllowedFile = "" }()
	now := time.Now()
	a := Allowed{"example.com": 0, "click.mail.test": now.Add(time.Hour).Unix(), "old.test": now.Add(-time.Minute).Unix()}
	if err := SaveAllowed(a); err != nil {
		t.Fatal(err)
	}
	b := LoadAllowed()
	if len(b) != 2 {
		t.Fatalf("an expired one was kept: %v", b)
	}
	for name, want := range map[string]bool{"example.com": true, "www.example.com": true, "EXAMPLE.com.": true,
		"notexample.com": false, "click.mail.test": true, "mail.test": false, "old.test": false, "com": false} {
		if _, ok := b.Until(name, now); ok != want {
			t.Errorf("Until(%q) = %v, want %v", name, ok, want)
		}
	}
	if got := b.Names(); len(got) != 2 || got[0] != "click.mail.test" {
		t.Errorf("Names: %v (the one blocked again soonest first)", got)
	}
	for in, want := range map[string]string{"https://Ads.Example.com/path?x=1": "ads.example.com", "*.example.com": "example.com",
		"example.com:443": "example.com", "localhost": "", "bad name.com": "", "exa<mple.com": ""} {
		if got := CleanName(in); got != want {
			t.Errorf("CleanName(%q) = %q, want %q", in, got, want)
		}
	}
}

// An unblocked site is passed on (even under a blocked domain, even disguised); a blocked one is remembered in
// Recent; with the block page, blocked names point at the page briefly, with no IPv6 answer.
func TestServerAllowedAndPage(t *testing.T) {
	up := fakeUpstream(t, "")
	r := NewRules()
	r.AddDomain("taboola.com", WhyList)
	s := &Server{Version: "test", Upstreams: func() []string { return []string{up} }, Timeout: time.Second}
	s.SetRules(r)
	s.SetAllowed(Allowed{"click.taboola.com": time.Now().Add(time.Hour).Unix()})
	addr := serve(t, s)

	resp, err := exchangeUDP(addr, query("click.taboola.com", typeA), time.Second)
	if err != nil || answerIP(t, resp).String() != "93.184.216.34" {
		t.Fatalf("unblocked site not passed on: %v %x", err, resp)
	}
	resp, _ = exchangeUDP(addr, query("us-cds.taboola.com", typeA), time.Second)
	if !answerIP(t, resp).Equal(net.IPv4zero) {
		t.Fatalf("still blocked: %x", resp)
	}
	if rec := s.Recent(); len(rec) != 1 || rec[0].Name != "us-cds.taboola.com" || rec[0].Times != 1 {
		t.Errorf("recent: %+v", rec)
	}
	s.SetPage(net.ParseIP(PageAddr))
	resp, _ = exchangeUDP(addr, query("us-cds.taboola.com", typeA), time.Second)
	if answerIP(t, resp).String() != PageAddr {
		t.Fatalf("with the page: %x", resp)
	}
	if ttl := resp[len(resp)-10 : len(resp)-6]; ttl[3] != pageTTL {
		t.Errorf("page answer's TTL %v", ttl)
	}
	resp, _ = exchangeUDP(addr, query("us-cds.taboola.com", typeAAAA), time.Second)
	if an := int(resp[6])<<8 | int(resp[7]); an != 0 {
		t.Errorf("IPv6 answers with the page: %d", an)
	}
	if rec := s.Recent(); rec[0].Times != 3 {
		t.Errorf("recent counts: %+v", rec)
	}
}

func testPage(t *testing.T) (*pageServer, *[]string) {
	c, k, err := makeCA(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cb, _ := pem.Decode(c)
	kb, _ := pem.Decode(k)
	ca, _ := x509.ParseCertificate(cb.Bytes)
	key, _ := x509.ParseECPrivateKey(kb.Bytes)
	r := NewRules()
	r.AddDomain("ads.example.com", WhyList)
	r.AddExact("login-bank.example.net", WhyScam)
	s := &Server{}
	s.SetRules(r)
	s.SetAllowed(Allowed{})
	var allowed []string
	p := &pageServer{srv: s, ca: ca, caKey: key, leafKey: key, secret: []byte("secret"), certs: map[string]*tls.Certificate{},
		describe: func(h string) string { return "Example Ads" }}
	p.allow = func(name string, until int64) {
		allowed = append(allowed, name)
		a := s.Allowed()
		a[name] = until
		s.SetAllowed(a)
	}
	return p, &allowed
}

func TestPage(t *testing.T) {
	p, allowed := testPage(t)
	get := func(host, dest string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "https://"+host+"/article?id=1", nil)
		req.Header.Set("Accept", "text/html")
		if dest != "" {
			req.Header.Set("Sec-Fetch-Dest", dest)
		}
		w := httptest.NewRecorder()
		p.ServeHTTP(w, req)
		return w
	}
	if w := get("ads.example.com", "image"); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Errorf("a picture got %d %q", w.Code, w.Body.String())
	}
	if w := get("example.org", "document"); w.Code != http.StatusNotFound {
		t.Errorf("a name that isn't blocked got %d", w.Code)
	}
	w := get("ads.example.com", "document")
	body := w.Body.String()
	if w.Code != http.StatusForbidden || !strings.Contains(body, "Privatize blocked this site") || !strings.Contains(body, "Example Ads") ||
		!strings.Contains(body, "Unblock for 1 hour") || w.Header().Get("Connection") != "close" ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("page: %d %v\n%s", w.Code, w.Header(), body)
	}
	tok := regexp.MustCompile(`name="t" value="([0-9a-f]+)"`).FindStringSubmatch(body)
	if tok == nil {
		t.Fatal("no token on the page")
	}
	post := func(host, token, origin, site, how string) *httptest.ResponseRecorder {
		form := url.Values{"t": {token}, "for": {how}, "p": {"/article?id=1"}}
		req := httptest.NewRequest("POST", "https://"+host+unblockPath, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		w := httptest.NewRecorder()
		p.ServeHTTP(w, req)
		return w
	}
	// Another site can't press the button: wrong origin, cross-site, or no token.
	for _, c := range [][3]string{{tok[1], "https://evil.test", ""}, {tok[1], "", "cross-site"}, {"", "https://ads.example.com", "same-origin"},
		{p.token("other.example.com"), "https://ads.example.com", "same-origin"}} {
		if w := post("ads.example.com", c[0], c[1], c[2], "hour"); w.Code != http.StatusForbidden {
			t.Errorf("%v: %d", c, w.Code)
		}
	}
	if len(*allowed) != 0 {
		t.Fatalf("unblocked without the page's button: %v", *allowed)
	}
	w = post("ads.example.com", tok[1], "https://ads.example.com", "same-origin", "hour")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/article?id=1" || len(*allowed) != 1 || (*allowed)[0] != "ads.example.com" {
		t.Fatalf("unblock: %d %v %v", w.Code, w.Header(), *allowed)
	}
	if u := p.srv.Allowed()["ads.example.com"]; u < time.Now().Add(59*time.Minute).Unix() {
		t.Errorf("unblocked until %d", u)
	}
	if w := get("ads.example.com", "document"); !strings.Contains(w.Body.String(), "Opening it") {
		t.Errorf("after unblocking: %s", w.Body.String())
	}
	// A scam site: no buttons, and the button's address refuses.
	w = get("login-bank.example.net", "document")
	if !strings.Contains(w.Body.String(), "scam site") || strings.Contains(w.Body.String(), "Unblock for 1 hour") {
		t.Errorf("scam page: %s", w.Body.String())
	}
	if w := post("login-bank.example.net", p.token("login-bank.example.net"), "https://login-bank.example.net", "same-origin", "always"); w.Code != http.StatusForbidden {
		t.Errorf("scam unblocked from the page: %d", w.Code)
	}
	// Escaping: a name can't put markup on the page.
	if strings.Contains(p.render("ads.example.com", `/"><script>x</script>`, "n"), "<script>x") {
		t.Error("the address isn't escaped")
	}
}

func TestPageCertificates(t *testing.T) {
	p, _ := testPage(t)
	if _, err := p.certificate(&tls.ClientHelloInfo{ServerName: "www.bank.example"}); err == nil {
		t.Error("made a certificate for a name it isn't blocking")
	}
	c, err := p.certificate(&tls.ClientHelloInfo{ServerName: "pixel.ads.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(p.ca)
	if _, err := c.Leaf.Verify(x509.VerifyOptions{DNSName: "pixel.ads.example.com", Roots: pool}); err != nil {
		t.Errorf("doesn't check out: %v", err)
	}
	if c.Leaf.NotAfter.Sub(c.Leaf.NotBefore) > 8*24*time.Hour {
		t.Errorf("lasts %v", c.Leaf.NotAfter.Sub(c.Leaf.NotBefore))
	}
	if !p.ca.MaxPathLenZero || len(p.ca.ExcludedDNSDomains) == 0 {
		t.Error("the certificate authority isn't limited")
	}
}
