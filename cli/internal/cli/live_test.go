package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
	v.setBlocking(true, 488638, map[string]bool{"graph.facebook.com": true})
	frame := func() string { v.step(liveStart); return strings.Join(v.frame(110, 30, liveStart), "\n") }
	idle := frame()
	for _, want := range []string{"Blocking on", "488,638 addresses are stopped on " + thisComputerInText(), "New ones are blocked as they show up"} {
		if !strings.Contains(idle, want) {
			t.Errorf("missing %q:\n%s", want, idle)
		}
	}
	if strings.Contains(idle, "Watching only") {
		t.Errorf("says watching only with blocking on:\n%s", idle)
	}

	// A blocked address that still shows up (a browser asking for its HTTPS record) counts as blocked.
	v.add(logs.Event{Time: liveStart, Host: "graph.facebook.com", Type: "Type65"}, liveStart)
	if f := frame(); !strings.Contains(f, "tracking request blocked") || !strings.Contains(f, "nothing got through") || !strings.Contains(f, "blocked") {
		t.Errorf("not shown as blocked:\n%s", f)
	}
	if len(v.pending) != 0 {
		t.Errorf("asked to block an address that's blocked already: %v", v.pending)
	}

	// One that isn't on the list got through: it's handed to the blocker once, then shows as blocked now.
	v.add(logs.Event{Time: liveStart, Host: "us-cds.taboola.com", Type: "A"}, liveStart)
	v.add(logs.Event{Time: liveStart.Add(3 * time.Second), Host: "us-cds.taboola.com", Type: "A"}, liveStart)
	if f := frame(); !strings.Contains(f, "2 got through") || !strings.Contains(f, "us-cds.taboola.com") {
		t.Errorf("no got through:\n%s", f)
	}
	if !slices.Equal(v.pending, []string{"us-cds.taboola.com"}) {
		t.Errorf("pending = %v", v.pending)
	}
	v.pending = nil
	v.confirm("us-cds.taboola.com")
	if f := frame(); !strings.Contains(f, "blocked now") || !strings.Contains(f, "1 address blocked since") {
		t.Errorf("not blocked now:\n%s", f)
	}

	// A site's own address that leads to a data collector is found from the answer, and blocked.
	v.add(logs.Event{Time: liveStart, Host: "metrics.example.com", Type: "A"}, liveStart)
	v.add(logs.Event{Time: liveStart, Host: "metrics.example.com", Aliases: []string{"example.com.ssl.sc.omtrdc.net"}}, liveStart)
	if f := frame(); !strings.Contains(f, "metrics.example.com") || !strings.Contains(f, "in disguise") || !strings.Contains(f, "Adobe") {
		t.Errorf("disguise not found:\n%s", f)
	}
	if !slices.Equal(v.pending, []string{"metrics.example.com"}) {
		t.Errorf("pending = %v", v.pending)
	}
	v.pending = nil

	// One whose name only looks like tracking waits for b.
	v.add(logs.Event{Time: liveStart, Host: "analytics.example-shop.com", Type: "A"}, liveStart)
	if f := frame(); !strings.Contains(f, "maybe tracking") || !strings.Contains(f, "b block maybe (1)") {
		t.Errorf("no suspect:\n%s", f)
	}
	if len(v.pending) != 0 {
		t.Errorf("blocked a guess without asking: %v", v.pending)
	}
	t.Log(frame())
	v.key("b")
	if !slices.Equal(v.pending, []string{"analytics.example-shop.com"}) {
		t.Errorf("b didn't block it: %v", v.pending)
	}
	if looksLikeTracking("statsbomb.com") || looksLikeTracking("stats.com") || !looksLikeTracking("stats.wp.com") {
		t.Error("looksLikeTracking matches parts of names, or the site's own name")
	}

	g := v.goodbye(liveStart.Add(time.Minute))
	for _, want := range []string{"with blocking on: 2 tracking requests blocked, from 3 data collectors, and 3 got through", "Live blocked 1 address that got through", "Nothing was sent anywhere"} {
		if !strings.Contains(g, want) {
			t.Errorf("goodbye misses %q:\n%s", want, g)
		}
	}
	// A DNS log is another computer's, or a whole home's: this computer's hosts file says nothing about it.
	v.here = false
	if f := frame(); strings.Contains(f, "Blocking on") || !strings.Contains(f, "Watching only") {
		t.Errorf("a log shows this computer's blocking:\n%s", f)
	}
}

func TestParseTcpdumpAnswers(t *testing.T) {
	e, ok := parseTcpdump("    1.1.1.1.53 > 10.0.0.2.5000: 1 2/0/0 metrics.example.com. CNAME example.com.ssl.sc.omtrdc.net., example.com.ssl.sc.omtrdc.net. A 66.235.1.2 (144)", liveStart)
	if !ok || e.Host != "metrics.example.com" || !slices.Equal(e.Aliases, []string{"example.com.ssl.sc.omtrdc.net"}) {
		t.Errorf("%+v %v", e, ok)
	}
	if e, ok := parseTcpdump("    10.0.0.2.5001 > 1.1.1.1.53: 2+ Type65? contentsquare.com. (35)", liveStart); !ok || e.Host != "contentsquare.com" || e.Type != "Type65" || e.Aliases != nil {
		t.Errorf("%+v %v", e, ok)
	}
	if _, ok := parseTcpdump("    1.1.1.1.53 > 10.0.0.2.5002: 3 1/0/0 www.example.org. A 93.184.216.34 (64)", liveStart); ok {
		t.Error("an answer without an alias isn't an event")
	}
	if _, ok := parseTcpdump("04:40:00.000000 IP (tos 0x0, ttl 64, id 1, offset 0, flags [none], proto UDP (17), length 65)", liveStart); ok {
		t.Error("tcpdump's -v header line isn't an event")
	}
}

// A reader left behind after live would take the menu's next key press.
func TestLiveKeyReaderStops(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	keys, done, stopped := make(chan string, 4), make(chan struct{}), make(chan struct{})
	go func() { readKeys(&slowReader{r}, keys, done); close(stopped) }()
	w.Write([]byte("p"))
	if k := <-keys; k != "p" {
		t.Fatal(k)
	}
	close(done)
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("the key reader kept going after live ended")
	}
}

// slowReader gives up after a tenth of a second without input, as the terminal does while live runs.
type slowReader struct{ r io.Reader }

func (s *slowReader) Read(p []byte) (int, error) {
	got := make(chan int, 1)
	go func() { n, _ := s.r.Read(p); got <- n }()
	select {
	case n := <-got:
		return n, nil
	case <-time.After(100 * time.Millisecond):
		return 0, io.EOF
	}
}

func TestSideAddress(t *testing.T) {
	for host, want := range map[string]bool{"metrics.site.com": true, "smetrics.site.co.uk": true, "site.com": false,
		"www.site.com": false, "shop.site.com": false} {
		if sideAddress(host) != want {
			t.Errorf("sideAddress(%q) = %v", host, !want)
		}
	}
}
