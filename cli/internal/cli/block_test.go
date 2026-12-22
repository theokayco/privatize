package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBlock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows always uses the core list; TestBlockCore covers it")
	}
	feedCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		feedCalls++
		w.Header().Set("Privatize-List-Version", "feed-9")
		w.Write([]byte("bad.example\nworse.example\naccounts.google.com\n"))
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "hosts")
	orig := "127.0.0.1 localhost\n10.0.0.5 ads.mopub.com\n"
	os.WriteFile(file, []byte(orig), 0o644)

	// Free: data collectors only, and a word about CLI Pro.
	a, out, _ := newApp(t, "")
	if code := a.Run([]string{"block", "on", "--hosts", file}); code != 0 {
		t.Fatal(code)
	}
	b, _ := os.ReadFile(file)
	s := string(b)
	if !strings.HasPrefix(s, orig) || !strings.Contains(s, "0.0.0.0 pixel.facebook.com\n") || strings.Contains(s, "bad.example") {
		t.Fatalf("%.400s", s)
	}
	if strings.Contains(s, "0.0.0.0 ads.mopub.com") || strings.Contains(s, "0.0.0.0 accounts.google.com") {
		t.Fatal("blocked a name the owner mapped, or a protected name")
	}
	if !strings.Contains(out.String(), "Now blocking") || !strings.Contains(out.String(), "With CLI Pro") {
		t.Fatal(out)
	}
	if strings.Contains(strings.ToLower(out.String()), "tracker") {
		t.Error("user-facing text says trackers")
	}

	// CLI Pro: the scam feed is added, and update keeps it.
	a, out, _ = newApp(t, "")
	t.Setenv("PRIVATIZE_API_BASE", srv.URL)
	t.Setenv("PRIVATIZE_API_KEY", "pvz_cli_whatever")
	if code := a.Run([]string{"block", "on", "--hosts", file}); code != 0 {
		t.Fatal(code)
	}
	b, _ = os.ReadFile(file)
	if !strings.Contains(string(b), "0.0.0.0 bad.example\n") || strings.Count(string(b), "# >>> privatize block") != 1 || strings.Contains(string(b), "0.0.0.0 accounts.google.com") {
		t.Fatalf("%.300s", b)
	}
	if !strings.Contains(out.String(), "scam sites") || !strings.Contains(out.String(), "every hour") {
		t.Fatal(out)
	}
	a, out, _ = newApp(t, "")
	t.Setenv("PRIVATIZE_API_BASE", srv.URL)
	t.Setenv("PRIVATIZE_API_KEY", "pvz_cli_whatever")
	if code := a.Run([]string{"block", "update", "--hosts", file, "--quiet"}); code != 0 || out.String() != "" || feedCalls != 2 {
		t.Fatal(code, out, feedCalls)
	}
	a, out, _ = newApp(t, "")
	if code := a.Run([]string{"block", "--json", "--hosts", file}); code != 0 {
		t.Fatal(code)
	}
	var st map[string]any
	json.Unmarshal([]byte(out.String()), &st)
	if st["on"] != true || st["scam_feed"] != "feed-9" || st["names"].(float64) < 1000 {
		t.Fatal(out)
	}

	// The feed failing changes nothing.
	before, _ := os.ReadFile(file)
	a, _, errb := newApp(t, "")
	t.Setenv("PRIVATIZE_API_KEY", "pvz_cli_whatever")
	if code := a.Run([]string{"block", "update", "--hosts", file}); code != ExitNetwork || !strings.Contains(errb.String(), "nothing was changed") {
		t.Fatal(code, errb)
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Fatal("the file changed after a failed download")
	}

	// Off gives the original back; off again is calm.
	a, out, _ = newApp(t, "")
	if code := a.Run([]string{"block", "off", "--hosts", file}); code != 0 || !strings.Contains(out.String(), "nothing else in it changed") {
		t.Fatal(code, out)
	}
	if b, _ := os.ReadFile(file); string(b) != orig {
		t.Fatalf("%q", b)
	}
	a, out, _ = newApp(t, "")
	if code := a.Run([]string{"block", "off", "--hosts", file}); code != 0 || !strings.Contains(out.String(), "already off") {
		t.Fatal(code, out)
	}
	a, out, _ = newApp(t, "")
	if code := a.Run([]string{"block", "--hosts", file}); code != 0 || !strings.Contains(out.String(), "Blocking is off") {
		t.Fatal(code, out)
	}
	a, _, _ = newApp(t, "")
	if code := a.Run([]string{"block", "sideways"}); code != ExitUsage {
		t.Fatal(code)
	}
}

func TestBlockNeedsAnAdministrator(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("root can write anywhere, and Windows ignores folder permissions set this way")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "hosts")
	os.WriteFile(file, []byte("127.0.0.1 localhost\n"), 0o444)
	os.Chmod(dir, 0o555)
	defer os.Chmod(dir, 0o755)
	a, _, errb := newApp(t, "")
	if code := a.Run([]string{"block", "on", "--hosts", file}); code != ExitInput || !strings.Contains(errb.String(), "needs an administrator") {
		t.Fatal(code, errb)
	}
}

func TestBlockCore(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("bad.example\n"))
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "hosts")
	os.WriteFile(file, []byte("127.0.0.1 localhost\r\n"), 0o644)
	a, out, _ := newApp(t, "")
	t.Setenv("PRIVATIZE_API_BASE", srv.URL)
	t.Setenv("PRIVATIZE_API_KEY", "pvz_cli_whatever")
	if code := a.Run([]string{"block", "on", "--core", "--hosts", file}); code != 0 {
		t.Fatal(code)
	}
	b, _ := os.ReadFile(file)
	s := string(b)
	lines := strings.Count(s, "\n")
	if !strings.Contains(s, "set=core") || lines < 3000 || lines > 9000 || strings.Contains(s, "bad.example") {
		t.Fatalf("%d lines\n%.300s", lines, s)
	}
	if !strings.Contains(s, "0.0.0.0 doubleclick.net\r\n:: doubleclick.net\r\n") {
		t.Fatal("the core list misses doubleclick.net, or the line endings aren't the file's")
	}
	if !strings.Contains(out.String(), "most common") || !strings.Contains(out.String(), "too big") {
		t.Fatal(out)
	}
	// update keeps the core list, and an unchanged list leaves the file alone.
	fi, _ := os.Stat(file)
	a, out, _ = newApp(t, "")
	if code := a.Run([]string{"block", "update", "--hosts", file}); code != 0 || !strings.Contains(out.String(), "already on and current") {
		t.Fatal(code, out)
	}
	if fi2, _ := os.Stat(file); !fi2.ModTime().Equal(fi.ModTime()) {
		t.Fatal("rewrote an unchanged file")
	}
	a, out, _ = newApp(t, "")
	if code := a.Run([]string{"block", "--hosts", file}); code != 0 || !strings.Contains(out.String(), "core list") {
		t.Fatal(code, out)
	}
}
