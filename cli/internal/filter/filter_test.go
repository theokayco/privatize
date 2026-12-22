package filter

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

func TestRules(t *testing.T) {
	r := NewRules()
	r.AddDomain("taboola.com", WhyList)
	r.AddExact("pixel.example.org", WhyList)
	r.AddDomain("co.uk", WhyList) // a public ending never matches as a domain above a name
	r.Protect("login.taboola.com")
	r = r.WithLearned([]string{"cdn.7kprtners.com"})
	cases := map[string]bool{
		"taboola.com": true, "us-cds.taboola.com": true, "a.b.taboola.com.": true, "TABOOLA.com": true,
		"nottaboola.com": false, "taboola.com.evil.net": false, "login.taboola.com": false,
		"pixel.example.org": true, "x.pixel.example.org": false, "example.org": false,
		"cdn.7kprtners.com": true, "7kprtners.com": false, "co.uk": true, "shop.co.uk": true,
		"localhost": false, "": false,
	}
	for name, want := range cases {
		if got, _ := r.Blocked(name); got != want {
			t.Errorf("Blocked(%q) = %v, want %v", name, got, want)
		}
	}
	if _, why := r.Blocked("cdn.7kprtners.com"); why != WhyLearned {
		t.Errorf("learned why = %q", why)
	}
	if r.Size() != 4 || r.Count(WhyLearned) != 1 {
		t.Errorf("size %d learned %d", r.Size(), r.Count(WhyLearned))
	}
}

func TestParseAndReply(t *testing.T) {
	q := query("Us-Cds.Taboola.com", typeA)
	qq, ok := parseQuery(q)
	if !ok || qq.name != "us-cds.taboola.com" || qq.qtype != typeA {
		t.Fatalf("parse: %+v %v", qq, ok)
	}
	resp := blockedReply(q, qq)
	if !sameID(q, resp) || binary.BigEndian.Uint16(resp[6:]) != 1 || resp[3]&0xf != 0 {
		t.Fatalf("blocked reply header %x", resp[:12])
	}
	if got := resp[len(resp)-4:]; string(got) != "\x00\x00\x00\x00" {
		t.Errorf("A answer %x", got)
	}
	q6 := query("x.taboola.com", typeAAAA)
	qq6, _ := parseQuery(q6)
	if r6 := blockedReply(q6, qq6); len(r6) != qq6.end+12+16 {
		t.Errorf("AAAA answer length %d", len(r6))
	}
	qh := query("x.taboola.com", 65)
	qqh, _ := parseQuery(qh)
	if rh := blockedReply(qh, qqh); binary.BigEndian.Uint16(rh[6:]) != 0 {
		t.Errorf("HTTPS question should get no records")
	}
	// A response isn't a query.
	if _, ok := parseQuery(resp); ok {
		t.Error("parsed a response as a query")
	}
}

// fakeUpstream answers every question with a CNAME to target (when set) and an A record, like a real server.
func fakeUpstream(t *testing.T, target string) string {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			q, ok := parseQuery(buf[:n])
			if !ok {
				continue
			}
			out := reply(buf[:n], q, rcodeNoError)
			if target != "" {
				var rd []byte
				for _, l := range strings.Split(target, ".") {
					rd = append(append(rd, byte(len(l))), l...)
				}
				out = addRecord(out, typeCNAME, 30, append(rd, 0))
			}
			out = addRecord(out, typeA, 30, []byte{93, 184, 216, 34})
			pc.WriteTo(out, from)
		}
	}()
	return pc.LocalAddr().String()
}

func serve(t *testing.T, s *Server) string {
	pc, ln, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close(); ln.Close() })
	go s.Serve(pc, ln)
	return pc.LocalAddr().String()
}

func answerIP(t *testing.T, resp []byte) net.IP {
	t.Helper()
	if len(resp) < 4 {
		t.Fatalf("short answer %x", resp)
	}
	return net.IP(resp[len(resp)-4:])
}

func TestServer(t *testing.T) {
	up := fakeUpstream(t, "")
	r := NewRules()
	r.AddDomain("taboola.com", WhyList)
	s := &Server{Version: "test", Upstreams: func() []string { return []string{up} }, Timeout: time.Second}
	s.SetRules(r)
	addr := serve(t, s)
	events, cancel := s.Subscribe()
	defer cancel()

	resp, err := exchangeUDP(addr, query("us-cds.taboola.com", typeA), time.Second)
	if err != nil || !answerIP(t, resp).Equal(net.IPv4zero) {
		t.Fatalf("blocked: %v %v", err, resp)
	}
	resp, err = exchangeUDP(addr, query("example.com", typeA), time.Second)
	if err != nil || answerIP(t, resp).String() != "93.184.216.34" {
		t.Fatalf("passed on: %v %x", err, resp)
	}
	resp, err = exchangeTCP(addr, query("example.com", typeA), time.Second)
	if err != nil || answerIP(t, resp).String() != "93.184.216.34" {
		t.Fatalf("over TCP: %v %x", err, resp)
	}
	resp, _ = exchangeUDP(addr, query(CanaryName, typeA), time.Second)
	if resp[3]&0xf != rcodeNXDomain {
		t.Errorf("Firefox's canary should get no such name, got code %d", resp[3]&0xf)
	}
	var got []Event
	for len(got) < 3 {
		select {
		case b := <-events:
			var e Event
			json.Unmarshal(b, &e)
			got = append(got, e)
		case <-time.After(2 * time.Second):
			t.Fatalf("events: %+v", got)
		}
	}
	if !got[0].Blocked || got[0].Name != "us-cds.taboola.com" || got[0].Why != WhyList || got[1].Blocked || got[1].Name != "example.com" {
		t.Errorf("events %+v", got)
	}
	if s.Lookups.Load() != 3 || s.Blocked.Load() != 1 {
		t.Errorf("counts %d %d", s.Lookups.Load(), s.Blocked.Load())
	}
}

func TestServerDisguise(t *testing.T) {
	up := fakeUpstream(t, "site.com.ssl.sc.omtrdc.net")
	r := NewRules()
	r.AddDomain("omtrdc.net", WhyList)
	s := &Server{Version: "test", Upstreams: func() []string { return []string{up} }, Timeout: time.Second}
	s.SetRules(r)
	addr := serve(t, s)
	resp, err := exchangeUDP(addr, query("metrics.site.com", typeA), time.Second)
	if err != nil || !answerIP(t, resp).Equal(net.IPv4zero) {
		t.Fatalf("a data collector in disguise should be blocked: %v %x", err, resp)
	}
	// The site's own front door is left alone, even when it points at the same service.
	resp, err = exchangeUDP(addr, query("www.site.com", typeA), time.Second)
	if err != nil || answerIP(t, resp).String() != "93.184.216.34" {
		t.Fatalf("front door: %v %x", err, resp)
	}
}

func TestServerNoUpstream(t *testing.T) {
	s := &Server{Version: "test", Upstreams: func() []string { return nil }}
	s.SetRules(NewRules())
	addr := serve(t, s)
	resp, err := exchangeUDP(addr, query("example.com", typeA), time.Second)
	if err != nil || resp[3]&0xf != rcodeServFail {
		t.Fatalf("with no DNS server to ask, the answer should be a failure at once: %v %x", err, resp)
	}
}

func TestControlAdd(t *testing.T) {
	s := &Server{Version: "test"}
	s.SetRules(NewRules())
	dir := t.TempDir()
	ln, err := net.Listen("unix", dir+"/c.sock")
	if err != nil {
		t.Skip("no unix sockets:", err)
	}
	defer ln.Close()
	go serveControl(ln, s, func(names []string) []string {
		s.SetRules(s.Rules().WithLearned(names))
		for _, n := range names {
			s.Publish(Event{Kind: "added", Name: n})
		}
		return names
	}, func(string, int64) {})
	c, err := net.Dial("unix", dir+"/c.sock")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	time.Sleep(50 * time.Millisecond) // subscribed
	c.Write([]byte("add cdn.7kprtners.com\n"))
	sc := bufio.NewScanner(c)
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if !sc.Scan() || !strings.Contains(sc.Text(), `"added"`) {
		t.Fatalf("no added event: %q", sc.Text())
	}
	if b, _ := s.Rules().Blocked("cdn.7kprtners.com"); !b {
		t.Error("not blocked after add")
	}
}

func TestToUpstreams(t *testing.T) {
	got := toUpstreams([]string{"192.168.1.1", "127.0.0.53", "::1", "fe80::1%en0", "192.168.1.1", "nonsense", "2001:4860:4860::8888"})
	want := "192.168.1.1:53 [fe80::1%en0]:53 [2001:4860:4860::8888]:53"
	if strings.Join(got, " ") != want {
		t.Errorf("got %v", got)
	}
}

func TestNoteStart(t *testing.T) {
	st := State{}
	now := time.Unix(1000, 0)
	for i := 0; i < 4; i++ {
		if noteStart(&st, now.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("gave up after %d starts", i+1)
		}
	}
	if !noteStart(&st, now.Add(5*time.Second)) {
		t.Error("five starts in a short time should give up")
	}
	st = State{Starts: []int64{1, 2, 3, 4}}
	if noteStart(&st, now) {
		t.Error("old starts shouldn't count")
	}
}

func TestCNAMEs(t *testing.T) {
	q := query("metrics.site.com", typeA)
	qq, _ := parseQuery(q)
	out := reply(q, qq, rcodeNoError)
	rd := []byte{4, 's', 'i', 't', 'e', 3, 'c', 'o', 'm', 0}
	out = addRecord(out, typeCNAME, 30, rd)
	if got := cnames(out); len(got) != 1 || got[0] != "site.com" {
		t.Errorf("cnames %v", got)
	}
	if cnames([]byte{1, 2, 3}) != nil {
		t.Error("short message")
	}
}

// An answer the filter makes itself carries back the query's EDNS OPT record, with its DO bit.
func TestReplyKeepsEDNS(t *testing.T) {
	q := query("x.doubleclick.net", typeA)
	binary.BigEndian.PutUint16(q[10:], 1)
	q = append(q, 0, 0, 41, 0x10, 0, 0, 0, 0x80, 0, 0, 0) // OPT: size 4096, DO set
	qq, ok := parseQuery(q)
	if !ok {
		t.Fatal("query with OPT not read")
	}
	r := withOPT(q, qq, blockedReply(q, qq))
	if binary.BigEndian.Uint16(r[10:]) != 1 || binary.BigEndian.Uint16(r[6:]) != 1 {
		t.Fatalf("counts %x", r[:12])
	}
	opt := r[len(r)-11:]
	if opt[0] != 0 || binary.BigEndian.Uint16(opt[1:]) != 41 || binary.BigEndian.Uint16(opt[7:])&0x8000 == 0 {
		t.Errorf("OPT %x", opt)
	}
	// Without one, nothing is added.
	p := query("x.doubleclick.net", typeA)
	pq, _ := parseQuery(p)
	if r := withOPT(p, pq, blockedReply(p, pq)); binary.BigEndian.Uint16(r[10:]) != 0 {
		t.Errorf("OPT added to a query without one")
	}
}

// Sign-in addresses are never blocked, even when a list or the owner names them.
func TestSignInNeverBlocked(t *testing.T) {
	r := NewRules()
	r.AddDomain("apple.com", WhyList)
	r.AddExact("login.live.com", WhyList)
	r.AddLearned("appleid.apple.com")
	for _, h := range []string{"appleid.apple.com", "x.idmsa.apple.com", "login.live.com", "Accounts.Google.com.", "api.privatize.app"} {
		if b, _ := r.Blocked(h); b {
			t.Errorf("%s blocked", h)
		}
	}
	if b, _ := r.Blocked("metrics.apple.com"); !b {
		t.Error("the rest of a listed domain isn't blocked")
	}
}
