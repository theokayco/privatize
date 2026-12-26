package filter

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Names the filter answers itself.
const (
	// CanaryName is how Firefox asks whether the network filters lookups; answering "no such name" keeps it from
	// switching on its own encrypted DNS, which would go around the filter.
	CanaryName = "use-application-dns.net"
	// StatusName answers a TXT question with the filter's version, so privatize can tell it's the one listening.
	StatusName = "status.filter.privatize.invalid"
)

// Event is one lookup the filter saw, or one name it added; live reads them.
type Event struct {
	Kind    string   `json:"e"` // "q" a lookup, "added" a name added to the block
	Time    int64    `json:"t"` // Unix milliseconds
	Name    string   `json:"n"`
	Type    string   `json:"q,omitempty"`
	Blocked bool     `json:"b,omitempty"`
	Why     string   `json:"why,omitempty"`
	Aliases []string `json:"c,omitempty"` // where the answer points (its CNAME chain), when it was passed on
	Until   int64    `json:"u,omitempty"` // "allowed": when it's blocked again, Unix seconds (0: never)
	Recent  []Recent `json:"l,omitempty"` // "recent": the names blocked lately, newest first

	Today json.RawMessage `json:"d,omitempty"` // "today": what's been counted today, from the Tally
}

// Tally keeps today's counts, for live and the menu to carry on from. It's called from many lookups at once.
type Tally interface {
	See(Event)
	// Today is everything counted today, for a connection that asks.
	Today() json.RawMessage
	// Counts is the same in numbers: lookups, tracking requests blocked and not, and by the hour.
	Counts() (lookups, blocked, through int64, hours []int64)
	// Save writes today's counts to dir, so a restart carries on.
	Save(dir string)
}

// Server answers lookups. Set Rules and Upstreams before Serve; both can be changed while it runs.
type Server struct {
	Version   string
	Upstreams func() []string // the network's DNS servers, "ip:53"; asked for each lookup passed on
	Timeout   time.Duration   // for each upstream; 2 s when zero

	rules   atomic.Pointer[Rules]
	allowed atomic.Pointer[Allowed]
	page    atomic.Pointer[net.IP] // with the block page on: where blocked names point (its server)
	recent  recentBlocks
	Tally   Tally // set before Serve; may be nil

	Lookups, Blocked, Failures atomic.Int64

	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

// SetRules replaces what the filter blocks, at once.
func (s *Server) SetRules(r *Rules) { s.rules.Store(r) }

// Rules is what the filter blocks now.
func (s *Server) Rules() *Rules {
	if r := s.rules.Load(); r != nil {
		return r
	}
	return NewRules()
}

// SetAllowed replaces the unblocked sites, at once.
func (s *Server) SetAllowed(a Allowed) { s.allowed.Store(&a) }

// Allowed is the unblocked sites now.
func (s *Server) Allowed() Allowed {
	if a := s.allowed.Load(); a != nil {
		return *a
	}
	return Allowed{}
}

// SetPage points blocked names at the block page's address (nil: 0.0.0.0, as without the page).
func (s *Server) SetPage(ip net.IP) {
	if ip == nil {
		s.page.Store(nil)
		return
	}
	s.page.Store(&ip)
}

// Recent is the names blocked lately, newest first (kept in memory only).
func (s *Server) Recent() []Recent { return s.recent.get() }

// blockedAnswer answers a blocked name: with the block page, its address for IPv4 (briefly, so an unblocked site
// opens within seconds) and nothing for IPv6; without it, 0.0.0.0 and ::.
func (s *Server) blockedAnswer(query []byte, q question) []byte {
	if p := s.page.Load(); p != nil {
		out := reply(query, q, rcodeNoError)
		if q.qtype == typeA {
			out = addRecord(out, typeA, pageTTL, (*p).To4())
		}
		return withOPT(query, q, out)
	}
	return withOPT(query, q, blockedReply(query, q))
}

// pageTTL is how long the system may remember a blocked answer with the block page on: short, as the page can
// unblock the site.
const pageTTL = 5

// Subscribe returns a channel of events, as JSON lines, until cancel is called. A slow reader misses events rather
// than slowing lookups down.
func (s *Server) Subscribe() (<-chan []byte, func()) {
	ch := make(chan []byte, 1024)
	s.mu.Lock()
	if s.subs == nil {
		s.subs = map[chan []byte]struct{}{}
	}
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			s.mu.Lock()
			delete(s.subs, ch)
			s.mu.Unlock()
		})
	}
}

// Publish sends an event to everyone subscribed.
func (s *Server) Publish(e Event) {
	if e.Time == 0 {
		e.Time = time.Now().UnixMilli()
	}
	if s.Tally != nil && e.Kind == "q" && e.Why != "check" {
		s.Tally.See(e)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.subs) == 0 {
		return
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	b = append(b, '\n')
	for ch := range s.subs {
		select {
		case ch <- b:
		default:
		}
	}
}

// Handle answers one query (the bytes of a DNS message). It returns nil when there's nothing to answer.
func (s *Server) Handle(query []byte, tcp bool) []byte {
	q, ok := parseQuery(query)
	if !ok {
		resp, err := s.forward(query, tcp)
		if err != nil {
			return nil
		}
		return resp
	}
	switch q.name {
	case CanaryName:
		return withOPT(query, q, reply(query, q, rcodeNXDomain))
	case StatusName:
		if q.qtype == typeTXT {
			return withOPT(query, q, txtReply(query, q, "privatize-filter "+s.Version))
		}
		return withOPT(query, q, reply(query, q, rcodeNoError))
	}
	if strings.HasSuffix(q.name, CheckSuffix) {
		s.Publish(Event{Kind: "q", Name: q.name, Type: typeName(q.qtype), Blocked: true, Why: "check"})
		return withOPT(query, q, blockedReply(query, q))
	}
	s.Lookups.Add(1)
	rules := s.Rules()
	if _, ok := s.Allowed().Until(q.name, time.Now()); ok { // unblocked by someone: passed on, disguised or not
		resp, err := s.forward(query, tcp)
		if err != nil {
			s.Failures.Add(1)
			return withOPT(query, q, reply(query, q, rcodeServFail))
		}
		s.Publish(Event{Kind: "q", Name: q.name, Type: typeName(q.qtype), Why: WhyAllowed, Aliases: cnames(resp)})
		return resp
	}
	if blocked, why := rules.Blocked(q.name); blocked {
		s.Blocked.Add(1)
		s.recent.note(q.name, why, time.Now())
		s.Publish(Event{Kind: "q", Name: q.name, Type: typeName(q.qtype), Blocked: true, Why: why})
		return s.blockedAnswer(query, q)
	}
	resp, err := s.forward(query, tcp)
	if err != nil {
		s.Failures.Add(1)
		return withOPT(query, q, reply(query, q, rcodeServFail))
	}
	aliases := cnames(resp)
	// A site's own address that leads to a blocked one is that data collector in disguise (metrics.site.com
	// pointing at Adobe's servers). A site's front door (www.site.com and the like) is left alone: a site can point
	// the page people open at a service that also collects data.
	if len(aliases) > 0 && SideAddress(q.name) && !rules.protected[q.name] {
		for _, al := range aliases {
			if b, _ := rules.Blocked(al); b {
				s.Blocked.Add(1)
				s.recent.note(q.name, WhyDisguise, time.Now())
				s.Publish(Event{Kind: "q", Name: q.name, Type: typeName(q.qtype), Blocked: true, Why: WhyDisguise, Aliases: aliases})
				return s.blockedAnswer(query, q)
			}
		}
	}
	s.Publish(Event{Kind: "q", Name: q.name, Type: typeName(q.qtype), Aliases: aliases})
	return resp
}

// SideAddress is an address that isn't a site's own front door: not example.com, www.example.com or the like.
func SideAddress(host string) bool {
	labels := strings.Split(host, ".")
	if len(labels) < 3 {
		return false
	}
	switch labels[0] {
	case "www", "m", "app", "api", "shop", "store", "secure", "login", "account", "accounts", "auth", "mail", "web",
		"home", "my", "go", "cdn", "static", "img", "images", "media", "assets":
		return false
	}
	return true
}

var errNoUpstream = errors.New("no DNS server to pass lookups on to")

// forward passes a query on to the network's DNS servers, one after another, and returns the first answer.
func (s *Server) forward(query []byte, tcp bool) ([]byte, error) {
	var ups []string
	if s.Upstreams != nil {
		ups = s.Upstreams()
	}
	if len(ups) == 0 {
		return nil, errNoUpstream
	}
	timeout := s.Timeout
	if timeout == 0 {
		timeout = 2 * time.Second
	}
	var last error = errNoUpstream
	for _, up := range ups {
		var resp []byte
		var err error
		if tcp {
			// Some home routers don't answer over TCP: then UDP, which most answers fit.
			if resp, err = exchangeTCP(up, query, timeout); err != nil {
				resp, err = exchangeUDP(up, query, timeout)
			}
		} else {
			resp, err = exchangeUDP(up, query, timeout)
			if err == nil && truncated(resp) {
				if full, terr := exchangeTCP(up, query, timeout); terr == nil {
					resp = full
				}
			}
		}
		if err == nil {
			return resp, nil
		}
		last = err
	}
	return nil, last
}

func exchangeUDP(addr string, query []byte, timeout time.Duration) ([]byte, error) {
	c, err := net.DialTimeout("udp", addr, timeout)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(timeout))
	if _, err := c.Write(query); err != nil {
		return nil, err
	}
	buf := make([]byte, 65535)
	for {
		n, err := c.Read(buf)
		if err != nil {
			return nil, err
		}
		if sameID(query, buf[:n]) {
			return append([]byte(nil), buf[:n]...), nil
		}
	}
}

func exchangeTCP(addr string, query []byte, timeout time.Duration) ([]byte, error) {
	c, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(timeout))
	msg := binary.BigEndian.AppendUint16(nil, uint16(len(query)))
	if _, err := c.Write(append(msg, query...)); err != nil {
		return nil, err
	}
	return readTCPMessage(c)
}

func readTCPMessage(r io.Reader) ([]byte, error) {
	var l [2]byte
	if _, err := io.ReadFull(r, l[:]); err != nil {
		return nil, err
	}
	msg := make([]byte, binary.BigEndian.Uint16(l[:]))
	if _, err := io.ReadFull(r, msg); err != nil {
		return nil, err
	}
	return msg, nil
}

// Listen opens the filter's UDP and TCP sockets on addr ("127.0.0.1:53").
func Listen(addr string) (net.PacketConn, net.Listener, error) {
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		return nil, nil, err
	}
	ln, err := net.Listen("tcp", pc.LocalAddr().String())
	if err != nil {
		pc.Close()
		return nil, nil, err
	}
	return pc, ln, nil
}

// Serve answers lookups on pc and ln until both are closed.
func (s *Server) Serve(pc net.PacketConn, ln net.Listener) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		buf := make([]byte, 65535)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				continue
			}
			query := append([]byte(nil), buf[:n]...)
			go func() {
				if resp := s.Handle(query, false); resp != nil {
					pc.WriteTo(resp, from)
				}
			}()
		}
	}()
	go func() {
		defer wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				time.Sleep(10 * time.Millisecond)
				continue
			}
			go func() {
				defer c.Close()
				for {
					c.SetDeadline(time.Now().Add(10 * time.Second))
					query, err := readTCPMessage(c)
					if err != nil {
						return
					}
					resp := s.Handle(query, true)
					if resp == nil {
						return
					}
					if _, err := c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(resp))), resp...)); err != nil {
						return
					}
				}
			}()
		}
	}()
	wg.Wait()
}
