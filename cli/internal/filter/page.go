package filter

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"html"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The block page (opt-in: `privatize block page on`). With it on, the filter points blocked names at PageAddr
// instead of 0.0.0.0, and a small web server there shows a page saying what was blocked, with buttons to unblock
// it. PageAddr is in a range set aside for documentation (RFC 5737), kept on this computer's loopback interface:
// browsers treat it as an ordinary internet address, so a site that loads a blocked data collector doesn't make
// the browser ask to "access devices on your local network", as a 127.0.0.x address would.
//
// https needs a certificate the browser trusts for the blocked name. block page on makes a certificate authority
// that exists only on this computer (its key readable by administrators only, kept out of Time Machine), and
// the system trusts it. The server makes a certificate only for a name the filter is blocking (or just
// unblocked), never for anything else. block page off and block off remove it from the system and delete it.
const PageAddr = "192.0.2.78"

// File names in Dir().
const (
	pageCertFile = "page-ca.pem"
	pageKeyFile  = "page-ca.key"
)

// PageCAName is the certificate authority's name, as Keychain Access and the like show it.
const PageCAName = "Privatize Block Page (this computer only)"

// PageCAPath is the block page's certificate authority (its certificate only).
func PageCAPath() string { return filepath.Join(Dir(), pageCertFile) }

// makeCA makes the block page's certificate authority: ECDSA P-256, two years, and never for sign-in addresses.
func makeCA(now time.Time) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: PageCAName, Organization: []string{"Privatize"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(2, 0, 0),
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		ExcludedDNSDomains:    append([]string(nil), signIn...), // never for the sign-in pages it never blocks
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), nil
}

// ensureCA makes the certificate authority if there isn't one, and returns where its certificate is.
func ensureCA() (string, error) {
	cp, kp := filepath.Join(Dir(), pageCertFile), filepath.Join(Dir(), pageKeyFile)
	if _, _, err := loadCA(); err == nil {
		return cp, nil
	}
	c, k, err := makeCA(time.Now())
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return "", err
	}
	if err := writeAtomic(kp, k, 0o600); err != nil {
		return "", err
	}
	if err := writeAtomic(cp, c, 0o644); err != nil {
		return "", err
	}
	return cp, nil
}

func loadCA() (*x509.Certificate, *ecdsa.PrivateKey, error) {
	cb, err := os.ReadFile(filepath.Join(Dir(), pageCertFile))
	if err != nil {
		return nil, nil, err
	}
	kb, err := os.ReadFile(filepath.Join(Dir(), pageKeyFile))
	if err != nil {
		return nil, nil, err
	}
	c, _ := pem.Decode(cb)
	k, _ := pem.Decode(kb)
	if c == nil || k == nil {
		return nil, nil, errors.New("the block page's certificate is damaged")
	}
	cert, err := x509.ParseCertificate(c.Bytes)
	if err != nil {
		return nil, nil, err
	}
	key, err := x509.ParseECPrivateKey(k.Bytes)
	if err != nil {
		return nil, nil, err
	}
	if time.Now().After(cert.NotAfter.Add(-30 * 24 * time.Hour)) {
		return nil, nil, errors.New("the block page's certificate is about to run out")
	}
	return cert, key, nil
}

// caFingerprint is the SHA-1 of the certificate, as macOS's security tool names certificates.
func caFingerprint(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		return ""
	}
	return sha1Hex(blk.Bytes)
}

// PageOn turns the block page on: makes the certificate authority, has the system trust it, and restarts the
// filter with the page. Run as administrator, with the filter on.
func PageOn() error {
	st, ok := Active()
	if !ok {
		return errors.New("blocking with the Privatize filter isn't on")
	}
	path, err := ensureCA()
	if err != nil {
		return fmt.Errorf("making the certificate: %w", err)
	}
	if err := trustCA(path); err != nil {
		return fmt.Errorf("the system didn't trust the certificate: %w", err)
	}
	st.Page = true
	if err := SaveState(st); err != nil {
		return err
	}
	if err := restartService(); err != nil {
		return err
	}
	if !waitPage(10 * time.Second) {
		return errors.New("the filter started without the page; see " + LogPath())
	}
	FlushCache()
	return nil
}

// PageOff turns the block page off: the filter answers 0.0.0.0 again, and the certificate authority is removed
// from the system and deleted.
func PageOff() error {
	var first error
	if st, ok := LoadState(); ok && st.Page {
		st.Page = false
		if err := SaveState(st); err != nil {
			first = err
		}
		if st.GaveUp == "" {
			if err := restartService(); err != nil && first == nil {
				first = err
			}
		}
	}
	if err := removeCA(); err != nil && first == nil {
		first = err
	}
	removePageAddress()
	FlushCache()
	return first
}

// removeCA has the system stop trusting the certificate authority and deletes it.
func removeCA() error {
	cp := filepath.Join(Dir(), pageCertFile)
	if _, err := os.Stat(cp); err != nil {
		return nil
	}
	if err := untrustCA(cp); err != nil {
		return fmt.Errorf("the system still trusts the block page's certificate: %w", err)
	}
	os.Remove(filepath.Join(Dir(), pageKeyFile))
	os.Remove(cp)
	return nil
}

// PageActive says whether the block page answers now.
func PageActive() bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(PageAddr, "80"), time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func waitPage(timeout time.Duration) bool {
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if PageActive() {
			return true
		}
	}
	return false
}

// pageServer is the block page's web server, run by the filter.
type pageServer struct {
	srv      *Server
	allow    func(name string, until int64)
	describe func(name string) string // the company behind a name, if known
	ca       *x509.Certificate
	caKey    *ecdsa.PrivateKey
	leafKey  *ecdsa.PrivateKey
	secret   []byte // for the unblock buttons' tokens; new each time the filter starts

	mu    sync.Mutex
	certs map[string]*tls.Certificate
}

// startPage starts the block page on PageAddr, ports 80 and 443. It stops when ctx ends.
func startPage(ctx context.Context, srv *Server, allow func(string, int64), describe func(string) string) error {
	ca, caKey, err := loadCA()
	if err != nil {
		return err
	}
	if err := addPageAddress(); err != nil {
		return fmt.Errorf("the page's address: %w", err)
	}
	leaf, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	secret := make([]byte, 32)
	rand.Read(secret)
	p := &pageServer{srv: srv, allow: allow, describe: describe, ca: ca, caKey: caKey, leafKey: leaf, secret: secret,
		certs: map[string]*tls.Certificate{}}
	plain, err := net.Listen("tcp", net.JoinHostPort(PageAddr, "80"))
	if err != nil {
		return err
	}
	secure, err := net.Listen("tcp", net.JoinHostPort(PageAddr, "443"))
	if err != nil {
		plain.Close()
		return err
	}
	mk := func() *http.Server {
		hs := &http.Server{Handler: p, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
			WriteTimeout: 10 * time.Second, IdleTimeout: time.Second, MaxHeaderBytes: 16 << 10,
			TLSNextProto: map[string]func(*http.Server, *tls.Conn, http.Handler){}, // HTTP/1.1 only: no shared connections
			ErrorLog:     nil}
		hs.SetKeepAlivesEnabled(false)
		return hs
	}
	h1, h2 := mk(), mk()
	tlsLn := tls.NewListener(secure, &tls.Config{GetCertificate: p.certificate, MinVersion: tls.VersionTLS12,
		NextProtos: []string{"http/1.1"}})
	go h1.Serve(plain)
	go h2.Serve(tlsLn)
	go func() {
		<-ctx.Done()
		h1.Close()
		h2.Close()
		removePageAddress()
	}()
	return nil
}

// known says whether the page answers for host: a name the filter blocks, or one just unblocked.
func (p *pageServer) known(host string) bool {
	if host == "" || net.ParseIP(host) != nil {
		return false
	}
	if _, ok := p.srv.Allowed().Until(host, time.Now()); ok {
		return true
	}
	b, _ := p.srv.Rules().Blocked(host)
	return b
}

// certificate makes (and keeps for a while) a certificate for a blocked name, and refuses every other name.
func (p *pageServer) certificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	name := strings.TrimSuffix(strings.ToLower(hello.ServerName), ".")
	if !p.known(name) {
		return nil, errors.New("not a blocked name")
	}
	now := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	if c, ok := p.certs[name]; ok && c.Leaf != nil && now.Before(c.Leaf.NotAfter.Add(-time.Hour)) {
		return c, nil
	}
	if len(p.certs) > 5000 {
		p.certs = map[string]*tls.Certificate{}
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, err
	}
	notAfter := now.Add(7 * 24 * time.Hour)
	if notAfter.After(p.ca.NotAfter) {
		notAfter = p.ca.NotAfter
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: name},
		DNSNames:     []string{name},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, p.ca, &p.leafKey.PublicKey, p.caKey)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	c := &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: p.leafKey, Leaf: leaf}
	p.certs[name] = c
	return c, nil
}

// token is what an unblock button must send back: tied to the name and to this run of the filter, so another
// page can't make one up.
func (p *pageServer) token(host string) string {
	m := hmac.New(sha256.New, p.secret)
	m.Write([]byte(host))
	return hex.EncodeToString(m.Sum(nil))
}

const unblockPath = "/.privatize/unblock"

func (p *pageServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Connection", "close") // so the browser's next try looks the name up again, rather than coming back here
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	host := strings.ToLower(r.Host)
	if hh, _, err := net.SplitHostPort(host); err == nil {
		host = hh
	}
	host = strings.TrimSuffix(host, ".")
	if !p.known(host) {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	if r.URL.Path == unblockPath {
		p.unblock(w, r, host)
		return
	}
	// Pieces of other pages (scripts, pictures, beacons): nothing, at once.
	if d := r.Header.Get("Sec-Fetch-Dest"); d != "" && d != "document" {
		w.WriteHeader(http.StatusNoContent)
		return
	} else if d == "" && !strings.Contains(r.Header.Get("Accept"), "text/html") {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	nonce := make([]byte, 16)
	rand.Read(nonce)
	n := hex.EncodeToString(nonce)
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; script-src 'nonce-"+n+
		"'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusForbidden) // not the site: a page that says it was blocked
	if r.Method == http.MethodHead {
		return
	}
	fmt.Fprint(w, p.render(host, r.URL.RequestURI(), n))
}

// unblock is the buttons' answer: unblock host for an hour or for good, then back to the page asked for.
func (p *pageServer) unblock(w http.ResponseWriter, r *http.Request, host string) {
	if r.Method != http.MethodPost {
		http.Error(w, "Use the buttons on the page", http.StatusMethodNotAllowed)
		return
	}
	// Only this page's own buttons: same origin, with the token it was given.
	if o := r.Header.Get("Origin"); o != "" && o != "null" && o != "https://"+host && o != "http://"+host {
		http.Error(w, "Not from this page", http.StatusForbidden)
		return
	}
	if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "same-origin" {
		http.Error(w, "Not from this page", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || !hmac.Equal([]byte(r.PostForm.Get("t")), []byte(p.token(host))) {
		http.Error(w, "This page is out of date; reload it", http.StatusForbidden)
		return
	}
	if _, why := p.srv.Rules().Blocked(host); why == WhyScam {
		http.Error(w, "Scam sites can only be unblocked in Terminal", http.StatusForbidden)
		return
	}
	until := time.Now().Add(time.Hour).Unix()
	if r.PostForm.Get("for") == "always" {
		until = 0
	}
	p.allow(host, until)
	back := r.PostForm.Get("p")
	if !strings.HasPrefix(back, "/") || strings.HasPrefix(back, "//") || strings.ContainsAny(back, "\r\n\\") {
		back = "/"
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// render is the page itself.
func (p *pageServer) render(host, uri, nonce string) string {
	e := html.EscapeString
	until, allowed := p.srv.Allowed().Until(host, time.Now())
	_, why := p.srv.Rules().Blocked(host)
	company := ""
	if p.describe != nil {
		company = p.describe(host)
	}
	var title, lead, body, actions, script string
	switch {
	case allowed:
		title = "Unblocked"
		lead = e(host) + " is unblocked " + untilText(until) + "."
		body = `<p class="quiet" id="msg">Opening it&hellip;</p>`
		script = `<script nonce="` + nonce + `">let n=0;const go=()=>{if(++n>15){document.getElementById('msg').textContent='Still not open? Close this tab and open the site again: your browser is remembering the old address for a moment.';return}location.reload()};setTimeout(go,1500);</script>`
	case why == WhyScam:
		title = "Privatize blocked a scam site"
		lead = e(host) + " is on the list of scam sites. Sites like it pretend to be someone you trust to get your passwords, codes or money."
		body = `<p class="quiet">If you're sure it's safe, you can unblock it in Terminal:</p><pre>privatize allow ` + e(host) + `</pre>`
		actions = `<a class="button primary" id="back" href="about:blank">Go back</a>`
	default:
		title = "Privatize blocked this site"
		switch {
		case company != "":
			lead = e(host) + " belongs to " + e(company) + ", which collects data about the people who visit it."
		case why == WhyDisguise:
			lead = e(host) + " is a data collector under a site's own name."
		case why == WhyLearned:
			lead = e(host) + " was added to the block on this computer, as a data collector."
		default:
			lead = e(host) + " is on the lists of data collectors Privatize blocks."
		}
		body = `<p class="quiet">Often it's a link that goes through a data collector before the page you wanted. Unblocking lets it see this visit.</p>`
		tok := e(p.token(host))
		form := func(label, val, class string) string {
			return `<form method="post" action="` + unblockPath + `"><input type="hidden" name="t" value="` + tok +
				`"><input type="hidden" name="for" value="` + val + `"><input type="hidden" name="p" value="` + e(uri) +
				`"><button class="button ` + class + `" type="submit">` + label + `</button></form>`
		}
		actions = `<a class="button primary" id="back" href="about:blank">Go back</a>` +
			form("Unblock for 1 hour", "hour", "") + form("Always allow", "always", "")
	}
	if actions != "" {
		script += `<script nonce="` + nonce + `">const b=document.getElementById('back');if(b&&history.length>1){b.addEventListener('click',ev=>{ev.preventDefault();history.back()})}</script>`
	}
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>` + e(title) + `</title><meta name="robots" content="noindex"><style>
:root{color-scheme:light dark;--fg:#1d1d1f;--dim:#6e6e73;--bg:#fff;--panel:#f5f5f7;--blue:#0a6cff}
@media(prefers-color-scheme:dark){:root{--fg:#f5f5f7;--dim:#a1a1a6;--bg:#000;--panel:#1c1c1e;--blue:#3b8bff}}
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:var(--bg);color:var(--fg);font:17px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;padding:24px}
main{max-width:560px;width:100%}.mark{width:48px;height:48px;margin-bottom:24px;display:block}h1{font-size:32px;line-height:1.15;font-weight:600;letter-spacing:-.02em;margin:0 0 14px}
.lead{font-size:19px;margin:0 0 12px;overflow-wrap:anywhere}.quiet{color:var(--dim);margin:0 0 28px}pre{background:var(--panel);padding:12px 14px;border-radius:10px;overflow-x:auto;font-size:15px;margin:0 0 28px}
.actions{display:flex;flex-wrap:wrap;gap:10px}form{margin:0}.button{display:inline-block;font:inherit;font-size:16px;font-weight:500;padding:11px 20px;border-radius:999px;border:0;cursor:pointer;text-decoration:none;background:var(--panel);color:var(--fg)}
.button.primary{background:var(--blue);color:#fff}footer{margin-top:44px;color:var(--dim);font-size:14px}
</style></head><body><main><img class="mark" alt="Privatize" src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(pageSwirl) + `"><h1>` + e(title) + `</h1><p class="lead">` + lead + `</p>` + body +
		`<div class="actions">` + actions + `</div><footer>Shown by Privatize on this computer. Nothing about this visit was sent anywhere.</footer></main>` +
		script + `</body></html>`
}

// untilText is "until 3:45 PM" or "for good".
func untilText(until int64) string {
	if until == 0 {
		return "for good"
	}
	return "until " + time.Unix(until, 0).Format("3:04 PM")
}

// pageSwirl is the Privatize swirl (web/assets/swirl-lock.png, made smaller), shown on the page as it is.
//
//go:embed page_swirl.png
var pageSwirl []byte

// sha1Hex is a certificate's SHA-1 fingerprint, as macOS's security tool names certificates.
func sha1Hex(b []byte) string {
	sum := sha1.Sum(b)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}
