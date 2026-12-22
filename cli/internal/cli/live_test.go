package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/logs"
)

var liveStart = time.Date(2026, 12, 21, 9, 0, 0, 0, time.Local)

func testView(t *testing.T, color bool) *liveView {
	t.Helper()
	ix, _, err := data.Index()
	if err != nil {
		t.Fatal(err)
	}
	return newLiveView(ix, "This Mac", "Listening.", color, liveStart)
}

func TestParseTcpdump(t *testing.T) {
	for line, want := range map[string]string{
		"12:00:00.000001 IP 10.0.0.2.51234 > 10.0.0.1.53: 4321+ A? graph.facebook.com. (36)":                                    "graph.facebook.com A",
		"12:00:00.000001 IP6 fe80::1.51234 > fe80::2.53: 4321+ [1au] Type65? Ad.DoubleClick.net. (47)":                          "ad.doubleclick.net Type65",
		"12:00:00.1 IP 10.0.0.2.5 > 1.1.1.1.53: Flags [P.], seq 1:40, ack 1, win 9, length 39 7+ AAAA? app.appsflyer.com. (37)": "app.appsflyer.com AAAA",
		"12:00:00.1 en0  Out IP 10.0.0.2.5 > 1.1.1.1.53: 7+ PTR? 1.0.0.127.in-addr.arpa. (37)":                                  "",
		"12:00:00.1 IP 1.1.1.1.53 > 10.0.0.2.5: 7 1/0/0 A 31.13.71.36 (52)":                                                     "",
		"12:00:00.1 IP 10.0.0.2.5 > 1.1.1.1.53: 7+ A? printer.local. (37)":                                                      "",
		"listening on all, link-type PKTAP":                                                                                     "",
	} {
		e, ok := parseTcpdump(line, liveStart)
		got := ""
		if ok {
			got = e.Host + " " + e.Type
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", line, got, want)
		}
	}
}

func TestLiveCounts(t *testing.T) {
	v := testView(t, false)
	at := liveStart
	see := func(host string, after time.Duration) {
		at = at.Add(after)
		v.add(logs.Event{Time: at, Host: host}, at)
	}
	see("graph.facebook.com", 0)
	see("graph.facebook.com", 10*time.Millisecond) // the IPv6 question for the same visit
	see("GRAPH.facebook.com", 10*time.Millisecond) // and again inside the tunnel
	see("connect.facebook.net", 0)
	see("example.org", 0)
	see("graph.facebook.com", 3*time.Second)
	if v.lookups != 4 || v.tracking != 3 || len(v.companies) != 1 || v.companies["meta"].count != 3 {
		t.Fatalf("lookups %d, tracking %d, companies %d", v.lookups, v.tracking, len(v.companies))
	}
	v.key("p")
	see("app.appsflyer.com", time.Second)
	if v.tracking != 3 {
		t.Error("counted while paused")
	}
	v.key("p")
	if v.tracking != 4 {
		t.Error("lost what arrived while paused")
	}
	for range 60 {
		v.step(at)
	}
	s := strings.Join(v.frame(110, 32, at), "\n")
	for _, want := range []string{"4 tracking", "AppsFlyer", "graph.facebook.com", "80% of 5 lookups", "to 2 data collectors"} {
		if want == "4 tracking" {
			want = "tracking requests"
		}
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if g := v.goodbye(at); !strings.Contains(g, "4 tracking requests to 2 data collectors") || !strings.Contains(g, "Busiest: Meta, AppsFlyer.") {
		t.Error(g)
	}
	if strings.Contains(strings.ToLower(s), "tracker") {
		t.Error("user-facing text says trackers")
	}
}

// Every size must fit: a line too long or too many would scroll the whole screen.
func TestLiveFits(t *testing.T) {
	for _, color := range []bool{false, true} {
		v := testView(t, color)
		at := liveStart
		for i := range 400 {
			for _, h := range demoVisits[i%len(demoVisits)] {
				at = at.Add(90 * time.Millisecond)
				v.add(logs.Event{Time: at, Host: h}, at)
			}
			v.step(at)
		}
		for _, sel := range []int{0, 1, 9} {
			v.key("esc")
			for range sel {
				v.key("down")
			}
			want := "Google"
			if c := v.companies[v.selected]; c != nil {
				want = c.sum.Name
			}
			for w := 20; w <= 160; w += 7 {
				for h := 5; h <= 60; h += 3 {
					f := v.frame(w, h, at)
					if len(f) > h {
						t.Fatalf("%dx%d: %d lines", w, h, len(f))
					}
					for _, l := range f {
						if visibleLen(l) > w && w >= 56 && h >= 16 {
							t.Fatalf("%dx%d: a line is %d wide: %q", w, h, visibleLen(l), l)
						}
					}
					if w >= 56 && h >= 16 && !strings.Contains(strings.Join(f, "\n"), want) {
						t.Fatalf("%dx%d doesn't show %s", w, h, want)
					}
				}
			}
		}
	}
}

func TestKeyNames(t *testing.T) {
	for in, want := range map[string]string{"\x1b[B\x1b[B": "down down", "\x1bOA": "up", "\x1b": "esc", "Q": "q", "\x1b[1;5Bq": "down q", "\x1b[3~p": "p"} {
		if got := strings.Join(keyNames(in), " "); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestLiveFollowsLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pihole.log")
	old := "Dec 21 09:00:00 dnsmasq[1]: query[A] old.example.org from 192.168.1.2\n"
	os.WriteFile(path, []byte(old), 0o600)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s, err := logSource(ctx, path, "", liveStart)
	if err != nil {
		t.Fatal(err)
	}
	next := func() string {
		select {
		case e := <-s.events:
			return e.Host
		case <-time.After(5 * time.Second):
			return "nothing"
		}
	}
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("Dec 21 09:00:01 dnsmasq[1]: query[A] graph.face")
	time.Sleep(300 * time.Millisecond)
	f.WriteString("book.com from 192.168.1.2\n")
	f.Close()
	if h := next(); h != "graph.facebook.com" {
		t.Error("appended line:", h)
	}
	os.Rename(path, path+".1")
	os.WriteFile(path, []byte("Dec 21 09:00:02 dnsmasq[1]: query[A] app.appsflyer.com from 192.168.1.2\n"), 0o600)
	if h := next(); h != "app.appsflyer.com" {
		t.Error("after rotation:", h)
	}
}

func TestLiveNeedsTerminal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("live turns Windows away before it looks for a terminal")
	}
	a, _, errb := newApp(t, "")
	if code := a.Run([]string{"live", "--demo"}); code != ExitUsage || !strings.Contains(errb.String(), "needs a terminal") {
		t.Error(code, errb.String())
	}
}

func TestLiveSaysWhenBlockingIsOn(t *testing.T) {
	v := testView(t, false)
	v.here = true
	v.setBlocking(true, 488638)
	idle := strings.Join(v.frame(100, 30, liveStart), "\n")
	for _, want := range []string{"Blocking on", "488,638 addresses are stopped on " + thisComputerInText(), "Blocked ones never leave " + thisComputerInText()} {
		if !strings.Contains(idle, want) {
			t.Errorf("missing %q:\n%s", want, idle)
		}
	}
	if strings.Contains(idle, "Watching only") {
		t.Errorf("says watching only with blocking on:\n%s", idle)
	}
	v.add(logs.Event{Time: liveStart, Host: "graph.facebook.com"}, liveStart)
	v.step(liveStart)
	if f := strings.Join(v.frame(100, 30, liveStart), "\n"); !strings.Contains(f, "tracking request got through") {
		t.Errorf("no got through:\n%s", f)
	}
	if g := v.goodbye(liveStart.Add(time.Minute)); !strings.Contains(g, "with blocking on: 1 tracking request got through") {
		t.Error(g)
	}
	// A DNS log is another computer's, or a whole home's: this computer's hosts file says nothing about it.
	v.here = false
	if f := strings.Join(v.frame(100, 30, liveStart), "\n"); strings.Contains(f, "Blocking on") || !strings.Contains(f, "Watching only") {
		t.Errorf("a log shows this computer's blocking:\n%s", f)
	}
}
