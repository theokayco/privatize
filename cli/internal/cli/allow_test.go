package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/logs"
)

func TestAllow(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows uses the core list")
	}
	appBlocking = func() bool { return false }
	defer func() { appBlocking = filter.AppBlocking }()
	filter.AllowedFile = filepath.Join(t.TempDir(), "allowed.json")
	defer func() { filter.AllowedFile = "" }()

	a, out, _ := newApp(t, "")
	if code := a.Run([]string{"allow"}); code != 0 || !strings.Contains(out.String(), "Nothing is unblocked") {
		t.Fatalf("list: %d %s", code, out.String())
	}
	a, _, errOut := newApp(t, "")
	if code := a.Run([]string{"allow", "not a site"}); code != ExitUsage {
		t.Errorf("bad name: %d %s", code, errOut.String())
	}
	a, out, _ = newApp(t, "")
	if code := a.Run([]string{"allow", "accounts.google.com"}); code != 0 || !strings.Contains(out.String(), "never blocked") {
		t.Errorf("sign-in: %d %s", code, out.String())
	}
	if os.Geteuid() != 0 {
		a, _, errOut = newApp(t, "")
		if code := a.Run([]string{"allow", "us-cds.taboola.com"}); code != ExitInput || !strings.Contains(errOut.String(), "sudo privatize allow us-cds.taboola.com") {
			t.Errorf("without an administrator: %d %s", code, errOut.String())
		}
	}

	// The hosts file leaves out an unblocked site (and everything under it).
	filter.SaveAllowed(filter.Allowed{"taboola.com": 0})
	file := filepath.Join(t.TempDir(), "hosts")
	os.WriteFile(file, []byte("127.0.0.1 localhost\n"), 0o644)
	a, _, _ = newApp(t, "")
	if code := a.Run([]string{"block", "on", "--no-filter", "--hosts", file}); code != 0 {
		t.Fatal(code)
	}
	b, _ := os.ReadFile(file)
	if strings.Contains(string(b), " taboola.com\n") || strings.Contains(string(b), ".taboola.com\n") || !strings.Contains(string(b), "www.google-analytics.com") {
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasSuffix(l, ".taboola.com") {
				t.Log(l)
			}
		}
		t.Errorf("hosts file has an unblocked site")
	}
	a, out, _ = newApp(t, "")
	a.Run([]string{"allow"})
	if !strings.Contains(out.String(), "taboola.com") || !strings.Contains(out.String(), "for good") {
		t.Errorf("list: %s", out.String())
	}
}

// u in live unblocks the address blocked last (of the picked company, when one is picked), and live never blocks
// an unblocked site again when it gets through.
func TestLiveUnblock(t *testing.T) {
	v := testView(t, false)
	v.here = true
	v.setBlocking(true, 100, map[string]bool{"graph.facebook.com": true})
	v.add(logs.Event{Time: liveStart, Host: "graph.facebook.com", Type: "A"}, liveStart)
	if !strings.Contains(strings.Join(v.frame(120, 30, liveStart), "\n"), "u unblock") {
		t.Fatal("no u key")
	}
	v.key("u")
	if len(v.unblocks) != 1 || v.unblocks[0] != "graph.facebook.com" {
		t.Fatalf("u: %v", v.unblocks)
	}
	v.unblocks = nil
	v.allowed = filter.Allowed{"facebook.com": time.Now().Add(time.Hour).Unix()}
	v.add(logs.Event{Time: liveStart.Add(time.Second), Host: "connect.facebook.net", Type: "A"}, liveStart.Add(time.Second))
	v.add(logs.Event{Time: liveStart.Add(20 * time.Second), Host: "graph.facebook.com", Type: "A"}, liveStart.Add(20*time.Second))
	for _, p := range v.pending {
		if strings.HasSuffix(p, "facebook.com") {
			t.Errorf("live blocked an unblocked site: %v", v.pending)
		}
	}
	if !strings.Contains(strings.Join(v.frame(120, 30, liveStart.Add(21*time.Second)), "\n"), "unblocked") {
		t.Errorf("Just now doesn't say unblocked:\n%s", strings.Join(v.frame(120, 30, liveStart.Add(21*time.Second)), "\n"))
	}
}
