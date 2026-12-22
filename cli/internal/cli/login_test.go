package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/theokayco/privatize/cli/internal/config"
)

// loginServer answers like the API: two "waiting" polls, then the given answer. It records what it was sent.
func loginServer(t *testing.T, status int, answer string) (*httptest.Server, *[]string) {
	t.Helper()
	polls, seen := 0, &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := new(strings.Builder)
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		_ = json.NewEncoder(b).Encode(m)
		*seen = append(*seen, r.URL.Path+" "+r.Header.Get("Authorization")+" "+strings.TrimSpace(b.String()))
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/cli/login":
			w.Write([]byte(`{"device_code":"dvc_x","user_code":"BCDF-GHJK","verification_uri_complete":"https://dev.example/connect#BCDF-GHJK","expires_in":900}`))
		case "/v1/cli/login/poll":
			if polls++; polls < 3 {
				w.WriteHeader(202)
				w.Write([]byte(`{"status":"waiting"}`))
				return
			}
			w.WriteHeader(status)
			w.Write([]byte(answer))
		default:
			w.Write([]byte(`{"disconnected":true}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, seen
}

// realKey is made up, with a checksum that fits.
func realKey(t *testing.T) string {
	t.Helper()
	k := "pvz_live_sk_" + "0123456789ABCDEFGHIJKLMNOPQRST4PMbyp"
	if _, _, ok := config.KeyKind(k); !ok {
		t.Fatal("bad test key")
	}
	return k
}

func TestBrowserLogin(t *testing.T) {
	key := realKey(t)
	srv, seen := loginServer(t, 200, `{"status":"connected","key":"`+key+`","name":"Mac","email":"me@example.com","cli_pro_until":null}`)
	a, out, errb := newApp(t, "")
	t.Setenv("PRIVATIZE_API_BASE", srv.URL)
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
	t.Setenv("DISPLAY", ":0")
	opened := ""
	a.OpenURL = func(u string) error { opened = u; return nil }
	if code := a.Run([]string{"login"}); code != 0 {
		t.Fatal(code, out, errb)
	}
	if opened != "https://dev.example/connect#BCDF-GHJK" {
		t.Fatal(opened)
	}
	s := out.String()
	if !strings.Contains(s, "Your code: BCDF-GHJK") || !strings.Contains(s, "Signed in as me@example.com") || strings.Contains(s, key) || strings.Contains(s, "dvc_x") {
		t.Fatal(s)
	}
	p := filepath.Join(os.Getenv("PRIVATIZE_CONFIG_DIR"), "config.json")
	if fi, err := os.Stat(p); err != nil || (os.PathSeparator == '/' && fi.Mode().Perm() != 0o600) {
		t.Fatal(err, fi.Mode())
	}
	if k, src := config.Key(); k != key || src != "login" {
		t.Fatal(k, src)
	}
	host, _ := os.Hostname()
	if first := (*seen)[0]; host != "" && strings.Contains(first, host) {
		t.Fatal("sent the computer's name: " + first)
	}
	// Signing in again replaces this computer's key and stops the old one.
	*seen = nil
	if code := a.Run([]string{"login", "--no-browser"}); code != 0 {
		t.Fatal(code, errb)
	}
	if last := (*seen)[len(*seen)-1]; !strings.HasPrefix(last, "/v1/cli/logout Bearer "+key) {
		t.Fatal(last)
	}
	// Signing out tells the API and removes the key.
	*seen = nil
	if code := a.Run([]string{"logout"}); code != 0 || len(*seen) != 1 || !strings.HasPrefix((*seen)[0], "/v1/cli/logout Bearer "+key) {
		t.Fatal(code, *seen)
	}
	if k, _ := config.Key(); k != "" {
		t.Fatal(k)
	}
}

func TestBrowserLoginNotOverSSH(t *testing.T) {
	srv, _ := loginServer(t, 403, `{"title":"That sign-in was turned down in the browser.","code":"login_declined","status":403}`)
	a, out, errb := newApp(t, "")
	t.Setenv("PRIVATIZE_API_BASE", srv.URL)
	t.Setenv("SSH_CONNECTION", "10.0.0.1 1 10.0.0.2 22")
	a.OpenURL = func(u string) error { t.Fatal("opened a browser over SSH"); return nil }
	if code := a.Run([]string{"login"}); code != ExitNeedsPro {
		t.Fatal(code)
	}
	if !strings.Contains(out.String(), "your phone included") || !strings.Contains(errb.String(), "turned down") {
		t.Fatal(out, errb)
	}
	if k, _ := config.Key(); k != "" {
		t.Fatal("saved a key after a refusal")
	}
}

func TestBrowserLoginGivesUp(t *testing.T) {
	srv, _ := loginServer(t, 202, `{"status":"waiting"}`)
	a, _, errb := newApp(t, "")
	t.Setenv("PRIVATIZE_API_BASE", srv.URL)
	if code := a.Run([]string{"login"}); code != ExitNetwork || !strings.Contains(errb.String(), "Nobody approved it in time") {
		t.Fatal(code, errb)
	}
}

func TestLogoutOffline(t *testing.T) {
	a, out, _ := newApp(t, "")
	if err := config.Save(config.Config{LicenseKey: realKey(t), SignedIn: true}); err != nil {
		t.Fatal(err)
	}
	if code := a.Run([]string{"logout"}); code != ExitNetwork || !strings.Contains(out.String(), "#computers") {
		t.Fatal(code, out)
	}
	if k, _ := config.Key(); k != "" {
		t.Fatal("still signed in here")
	}
}

func TestBrowserLoginSurvivesServerHiccup(t *testing.T) {
	key, polls := realKey(t), 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/cli/login" {
			w.Write([]byte(`{"device_code":"dvc_x","user_code":"BCDF-GHJK","verification_uri_complete":"https://dev.example/c","expires_in":900}`))
			return
		}
		switch polls++; polls {
		case 1:
			w.WriteHeader(502)
		case 2:
			w.WriteHeader(500)
			w.Write([]byte(`{"status":500,"code":"internal","title":"Something went wrong."}`))
		default:
			w.Write([]byte(`{"key":"` + key + `","name":"Mac","email":"me@example.com"}`))
		}
	}))
	defer srv.Close()
	a, _, errb := newApp(t, "")
	t.Setenv("PRIVATIZE_API_BASE", srv.URL)
	if code := a.Run([]string{"login", "--no-browser"}); code != 0 || polls < 3 {
		t.Fatal(code, polls, errb)
	}
}

// Pasting the key this computer already has keeps it working; pasting another one stops the old.
func TestPasteOwnKey(t *testing.T) {
	key, out := "pvz_cli_"+"nhj4eLUyzPeynAJboUIRVPQj3VXIiP2YoN0Z", []string{} // made up, with a checksum that fits
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out = append(out, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"type":"cli","email":"me@example.com","active_until":4102444800}`))
	}))
	defer srv.Close()
	a, _, errb := newApp(t, "")
	t.Setenv("PRIVATIZE_API_BASE", srv.URL)
	if err := config.Save(config.Config{LicenseKey: key, SignedIn: true}); err != nil {
		t.Fatal(err)
	}
	if code := a.Run([]string{"login", key}); code != 0 {
		t.Fatal(code, errb)
	}
	if strings.Contains(strings.Join(out, " "), "logout") {
		t.Fatal("disconnected itself", out)
	}
	if _, src := config.Key(); src != "login" {
		t.Fatal("no longer counted as signed in:", src)
	}
}

// upgrade goes ahead when CLI Pro has ended, uses the account this computer is signed in to, and keeps its key.
func TestUpgradeWhileSignedIn(t *testing.T) {
	key, paid, auth, asked := realKey(t), false, "", false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/cli/me" && paid:
			w.Write([]byte(`{"type":"cli","email":"me@example.com","active_until":4102444800}`))
		case r.URL.Path == "/v1/cli/me":
			w.Write([]byte(`{"type":"secret","email":"me@example.com","active_until":1}`))
		case strings.HasSuffix(r.URL.Path, "/logout"):
			t.Error("disconnected itself")
		case strings.Contains(r.URL.Path, "claim"):
			paid = true
			w.Write([]byte(`{"status":"complete","license_key":"` + key + `","plan":"monthly"}`))
		default:
			asked, auth = true, r.Header.Get("Authorization")
			w.Write([]byte(`{"checkout_url":"https://pay.example/x","claim_code":"clm_x"}`))
		}
	}))
	defer srv.Close()
	a, out, errb := newApp(t, "")
	t.Setenv("PRIVATIZE_API_BASE", srv.URL)
	if err := config.Save(config.Config{LicenseKey: key, SignedIn: true}); err != nil {
		t.Fatal(err)
	}
	if code := a.Run([]string{"upgrade", "--no-browser"}); code != 0 || !asked || auth != "Bearer "+key {
		t.Fatal(code, asked, auth, out, errb)
	}
	if !strings.Contains(out.String(), "every computer signed in to your account") {
		t.Fatal(out)
	}
	if _, src := config.Key(); src != "login" {
		t.Fatal(src)
	}
	asked = false
	if code := a.Run([]string{"upgrade", "--no-browser"}); code != 0 || asked || !strings.Contains(out.String(), "already has CLI Pro") {
		t.Fatal(code, asked, out)
	}
}

func TestLoginShowsQRForThePhone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/cli/login" {
			w.Write([]byte(`{"device_code":"dvc_x","user_code":"BCDF-GHJK","verification_uri_complete":"https://developer.privatize.net/dashboard/?connect#BCDF-GHJK","app_uri":"https://privatize.net/c#BCDF-GHJK","expires_in":900,"interval":2}`))
			return
		}
		w.Write([]byte(`{"status":"connected","key":"pvz_cli_nhj4eLUyzPeynAJboUIRVPQj3VXIiP2YoN0Z","name":"Mac","email":null,"from_app":true,"cli_pro_until":4102444800}`))
	}))
	defer srv.Close()
	a, out, errb := newApp(t, "")
	a.OutIsTTY, a.Color = true, true
	t.Setenv("PRIVATIZE_API_BASE", srv.URL)
	a.OpenURL = func(u string) error { t.Fatal("opened the browser while a QR code was showing"); return nil }
	if code := a.Run([]string{"login"}); code != ExitOK {
		t.Fatal(code, errb)
	}
	s := out.String()
	for _, want := range []string{"Link a Computer", "▀", "Type the Code: ", "Connected with Pro from the Privatize app.", "Settings → Linked Computers"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in:\n%s", want, s)
		}
	}
}

func TestLoginBrowserSkipsTheQRCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/cli/login" {
			w.Write([]byte(`{"device_code":"dvc_x","user_code":"BCDF-GHJK","verification_uri_complete":"https://developer.privatize.net/dashboard/?connect#BCDF-GHJK","app_uri":"https://privatize.net/c#BCDF-GHJK","expires_in":900,"interval":2}`))
			return
		}
		w.Write([]byte(`{"status":"connected","key":"pvz_cli_nhj4eLUyzPeynAJboUIRVPQj3VXIiP2YoN0Z","name":"Mac","email":"a@b.c","cli_pro_until":4102444800}`))
	}))
	defer srv.Close()
	a, out, errb := newApp(t, "")
	t.Setenv("PRIVATIZE_API_BASE", srv.URL)
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
	t.Setenv("DISPLAY", ":0")
	a.OutIsTTY, a.Color = true, true
	var opened string
	a.OpenURL = func(u string) error { opened = u; return nil }
	if code := a.Run([]string{"login", "--browser"}); code != ExitOK {
		t.Fatal(code, errb)
	}
	if strings.Contains(out.String(), "▀") || !strings.Contains(opened, "BCDF-GHJK") {
		t.Fatalf("opened %q, out:\n%s", opened, out.String())
	}
	if code := a.Run([]string{"login", "--browser", "--no-browser"}); code == ExitOK {
		t.Fatal("both flags accepted")
	}
}
