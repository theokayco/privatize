package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/theokayco/privatize/cli/internal/filter"
)

// At a terminal, a command that needs an administrator asks for the password and runs itself again; a script gets
// the message with sudo in it.
func TestAsksForThePasswordItself(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a Mac or Linux account that isn't root")
	}
	appBlocking = func() bool { return false }
	defer func() { appBlocking = filter.AppBlocking }()
	for _, line := range []string{"block on", "block on --no-scams", "allow taboola.com --for 30m", "block update"} {
		args := strings.Fields(line)
		a, _, errOut := newApp(t, "")
		var asked []string
		times := 0
		a.Elevate = func(x []string) (int, bool) { asked, times = x, times+1; return 7, true }
		if code := a.Run(args); code != ExitInput || !strings.Contains(errOut.String(), "sudo privatize "+args[0]) || times != 0 {
			t.Errorf("%s in a script: %d, asked %d times, %q", line, code, times, errOut.String())
		}
		a.InIsTTY, a.OutIsTTY = true, true
		if code := a.Run(args); code != 7 || !slices.Equal(asked, args) || times != 1 {
			t.Errorf("%s at a terminal: %d, ran %q %d times", line, code, asked, times)
		}
		if a.Run(append(args, "--quiet")); times != 1 {
			t.Errorf("%s --quiet asked for a password", line)
		}
	}
	// When the password can't be asked for, it says what to run, once.
	a, _, errOut := newApp(t, "")
	a.InIsTTY, a.OutIsTTY = true, true
	a.Elevate = func(x []string) (int, bool) { return a.Run(x), true }
	if code := a.Run([]string{"block", "on"}); code != ExitInput || strings.Count(errOut.String(), "needs an administrator") != 1 {
		t.Errorf("no way to ask: %d %q", code, errOut.String())
	}
}

func TestNaturalLookups(t *testing.T) {
	for line, want := range map[string]string{
		"graph.facebook.com":                "Social network",
		"https://ad.doubleclick.net/x?y=1":  "Google Ads",
		"graph.facebook.com api.stripe.com": "Stripe",
		"meta":                              "Can link what you do",
		"Google Ads":                        "Ad network",
		"company facebook":                  "Can link what you do",
		"company google":                    "\"google\" could be:",
		"company":                           "privatize company meta",
		"who example.com":                   "not on our lists",
	} {
		a, out, errOut := newApp(t, "")
		args := strings.Split(line, " ")
		if line == "Google Ads" {
			args = []string{line}
		}
		if code := a.Run(args); code != 0 || !strings.Contains(out.String(), want) {
			t.Errorf("%s: %d %s%s", line, code, out.String(), errOut.String())
		}
	}
	for line, want := range map[string]string{
		"blok": "privatize block`", "off": "privatize block off`", "unblock": "privatize allow`", "zzzzqq": "every command",
		"company appsflier": "Did you mean AppsFlyer?", "company zzzzqq": "See them all",
	} {
		a, _, errOut := newApp(t, "")
		if code := a.Run(strings.Fields(line)); code == 0 || !strings.Contains(errOut.String(), want) {
			t.Errorf("%s: %d %s", line, code, errOut.String())
		}
	}
	// A file isn't an address.
	log := filepath.Join(t.TempDir(), "pihole.log")
	os.WriteFile(log, []byte("x"), 0o600)
	a, _, errOut := newApp(t, "")
	if code := a.Run([]string{log}); code != ExitUsage || !strings.Contains(errOut.String(), "privatize scan ") {
		t.Errorf("a file: %d %s", code, errOut.String())
	}
	a, out, _ := newApp(t, "")
	if code := a.Run([]string{"graph.facebook.com", "--json"}); code != 0 || !json.Valid([]byte(out.String())) {
		t.Errorf("--json: %d %s", code, out.String())
	}
}

func TestWhoCardSaysWhetherItsBlocked(t *testing.T) {
	appBlocking = func() bool { return false }
	defer func() { appBlocking = filter.AppBlocking }()
	card := func(file, address string) string {
		a, out, _ := newApp(t, "")
		a.OutIsTTY, a.HostsFile, a.Width = true, file, 80
		if code := a.Run([]string{address}); code != 0 {
			t.Fatal(address, code)
		}
		for _, l := range strings.Split(out.String(), "\n") {
			if visibleLen(l) > 92 && typedAs() == "" { // on Windows it holds a whole path, and a terminal breaks the line (tidy)
				t.Errorf("too wide: %q", l)
			}
		}
		return out.String()
	}
	file := filepath.Join(t.TempDir(), "hosts")
	os.WriteFile(file, []byte("127.0.0.1 localhost\n"), 0o644)
	if s := card(file, "graph.facebook.com"); !strings.Contains(s, "Not blocked: blocking is off") {
		t.Error(s)
	}
	if s := card(file, "example.org"); strings.Contains(s, "locked") || !strings.Contains(s, "isn't proof") {
		t.Error(s)
	}
	a, _, _ := newApp(t, "")
	if code := a.Run([]string{"block", "on", "--no-filter", "--hosts", file}); code != 0 {
		t.Fatal(code)
	}
	if s := card(file, "graph.facebook.com"); !strings.Contains(s, "● Blocked on") {
		t.Error(s)
	}
}

func TestEveryCommandIsInHelp(t *testing.T) {
	a, out, _ := newApp(t, "")
	a.Run([]string{"--help"})
	pro := out.String()[strings.Index(out.String(), "CLI Pro, $"):strings.Index(out.String(), "privatize itself")]
	for _, c := range commands {
		if strings.Count(out.String(), "\n  "+c.name+" ") != 1 {
			t.Errorf("%s isn't in help once", c.name)
		}
		if inPro := strings.Contains(pro, "\n  "+c.name+" "); inPro != (c.group == groupPro) {
			t.Errorf("%s in the wrong group", c.name)
		}
	}
	if strings.Contains(pro, "allow") || strings.Contains(pro, "watch") {
		t.Error("a free command is listed under CLI Pro")
	}
}

func TestCompletion(t *testing.T) {
	for line, want := range map[string]string{
		"bl": "block\t", "block o": "off\t", "block page o": "on\t", "company app": "appsflyer\tAppsFlyer",
		"scan --t": "--top\t", "who --": "--json\tprint JSON", "completion z": "zsh\t",
	} {
		a, out, _ := newApp(t, "")
		if a.Run(append([]string{completeCommand}, strings.Split(line, " ")...)); !strings.Contains(out.String(), want) {
			t.Errorf("%q: %q", line, out.String())
		}
	}
	a, out, _ := newApp(t, "")
	if a.Run([]string{completeCommand, "scan", ""}); out.String() != "" { // files: the shell's own job
		t.Errorf("scan: %q", out.String())
	}
}

func TestNewerVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.8.0", "1.7.1", true}, {"1.10.0", "1.9.9", true}, {"1.7.1", "1.7.1", false}, {"1.7.0", "1.7.1", false},
		{"2.0.0", "1.99.99", true}, {"1.7.1", "0.1.0-dev", true}, {"1.8.0", "1.8.0-rc1", true}, {"1.8.0-rc1", "1.8.0", false}} {
		if got := newerVersion(c.a, c.b); got != c.want {
			t.Errorf("newerVersion(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

// A made-up release: a shell script that says it's the new version.
func release(t *testing.T, version, says string, spoil bool) string {
	var ar bytes.Buffer
	gz := gzip.NewWriter(&ar)
	tw := tar.NewWriter(gz)
	script := fmt.Sprintf("#!/bin/sh\necho '{\"version\":\"%s\"}'\n", says)
	tw.WriteHeader(&tar.Header{Name: "README.md", Typeflag: tar.TypeReg, Mode: 0o644, Size: 2})
	tw.Write([]byte("hi"))
	tw.WriteHeader(&tar.Header{Name: "privatize", Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(script))})
	tw.Write([]byte(script))
	tw.Close()
	gz.Close()
	name := fmt.Sprintf("privatize_%s_%s_%s.tar.gz", version, runtime.GOOS, runtime.GOARCH)
	sum := sha256.Sum256(ar.Bytes())
	if spoil {
		sum[0]++
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			http.Redirect(w, r, "/tag/v"+version, http.StatusFound)
		case "/download/v" + version + "/checksums.txt":
			fmt.Fprintf(w, "%x  other.tar.gz\n%x  %s\n", sha256.Sum256(nil), sum, name)
		case "/download/v" + version + "/" + name:
			w.Write(ar.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestUpdate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the made-up release is a shell script")
	}
	old := Version
	Version = "1.7.1"
	defer func() { Version = old }()
	run := func(url string, args ...string) (string, string, int, string) {
		dir := t.TempDir()
		exe := filepath.Join(dir, "privatize")
		os.WriteFile(exe, []byte("old"), 0o755)
		link := filepath.Join(t.TempDir(), "privatize") // found through a link on PATH, as many are
		os.Symlink(exe, link)
		a, out, errOut := newApp(t, "")
		a.Releases, a.Exe = url, link
		code := a.Run(append([]string{"update"}, args...))
		b, _ := os.ReadFile(exe)
		if left, _ := os.ReadDir(dir); len(left) != 1 {
			t.Errorf("left files behind: %v", left)
		}
		if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
			t.Error("the link was replaced")
		}
		return string(b), out.String() + errOut.String(), code, exe
	}
	if got, s, code, exe := run(release(t, "1.8.0", "1.8.0", false)); code != 0 || !strings.Contains(got, "1.8.0") || !strings.Contains(s, "is installed") {
		t.Errorf("update: %d %q %s", code, got, s)
	} else if fi, _ := os.Stat(exe); fi.Mode().Perm() != 0o755 {
		t.Errorf("mode %v", fi.Mode())
	}
	for what, c := range map[string]struct {
		url  string
		args []string
		code int
		says string
	}{
		"check only":     {release(t, "1.8.0", "1.8.0", false), []string{"--check"}, 0, "1.8.0 is out; you have 1.7.1"},
		"json":           {release(t, "1.8.0", "1.8.0", false), []string{"--check", "--json"}, 0, "\"update_available\": true"},
		"newest already": {release(t, "1.7.1", "1.7.1", false), nil, 0, "You have the newest version"},
		"older release":  {release(t, "1.6.0", "1.6.0", false), nil, 0, "You have the newest version"},
		"wrong checksum": {release(t, "1.8.0", "1.8.0", true), nil, ExitInput, "doesn't match the release's checksum"},
		"wrong program":  {release(t, "1.8.0", "9.9.9", false), nil, ExitInput, "doesn't run here"},
		"no connection":  {"http://127.0.0.1:1", nil, ExitNetwork, "Couldn't look for a new version"},
	} {
		if got, s, code, _ := run(c.url, c.args...); got != "old" || code != c.code || !strings.Contains(s, c.says) {
			t.Errorf("%s: %d %q %s", what, code, got, s)
		}
	}
}

// The data collectors people know best are blocked whichever way blocking works.
func TestBlocksTheBestKnown(t *testing.T) {
	rules, err := filterRules()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "hosts")
	for _, set := range []string{"--core", "--no-filter"} {
		os.WriteFile(file, []byte("127.0.0.1 localhost\n"), 0o644)
		a, _, _ := newApp(t, "")
		if code := a.Run([]string{"block", "on", set, "--hosts", file}); code != 0 {
			t.Fatal(set, code)
		}
		b, _ := os.ReadFile(file)
		have := map[string]bool{}
		for _, w := range strings.Fields(string(b)) {
			have[w] = true
		}
		for _, h := range []string{"connect.facebook.net", "graph.facebook.com", "tr.snapchat.com", "bat.bing.com", "www.google-analytics.com",
			"www.googletagmanager.com", "googleads.g.doubleclick.net", "pagead2.googlesyndication.com", "cdn.taboola.com", "app.adjust.com"} {
			if on, _ := rules.Blocked(h); !on || !have[h] {
				t.Errorf("%s: %s in the filter %v, in the hosts file %v", set, h, on, have[h])
			}
		}
		for _, h := range []string{"www.facebook.com", "www.bing.com", "www.instagram.com", "xp.apple.com", "gs-loc.ls-apple.com", "hubspot.com"} {
			if on, _ := rules.Blocked(h); on || have[h] {
				t.Errorf("%s: %s is blocked", set, h)
			}
		}
	}
}
