package filter

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// CheckSuffix marks the names privatize looks up to see that lookups reach the filter. The filter answers them
// itself, so they never leave the computer.
const CheckSuffix = ".filter-check.privatize.net"

// RunOptions is what the running filter needs from the rest of privatize.
type RunOptions struct {
	Version string
	// Rules builds what to block: the lists built in, plus Dir()'s scam list and learned addresses.
	Rules func() (*Rules, error)
	// Learned reads the learned addresses again (they change while the filter runs).
	Learned func() []string
	// GaveUp runs after the filter has put the system's lookups back by itself, so block can fall back to the
	// compact list in the hosts file.
	GaveUp func(reason string)
	// Describe names the company behind an address, for the block page ("" if it isn't known).
	Describe func(name string) string
	Tally    Tally // today's counts; may be nil
	Log      io.Writer
}

// Run is the filter itself, as the system runs it: `privatize filter run`. It returns when ctx ends.
func Run(ctx context.Context, o RunOptions) error {
	logf := func(format string, args ...any) {
		if o.Log != nil {
			fmt.Fprintf(o.Log, time.Now().Format("2006-01-02 15:04:05 ")+format+"\n", args...)
		}
	}
	st, ok := LoadState()
	if !ok || st.GaveUp != "" {
		logf("not turned on; nothing to do")
		return nil // blocking was turned off, or the filter gave up: don't start again until block on
	}
	giveUp := func(reason string) error {
		logf("giving up: %s", reason)
		if err := restoreSystem(st); err != nil {
			// Not given up until lookups are back: stop with an error, so the system starts this again and it
			// tries to put them back once more.
			logf("putting lookups back: %v", err)
			return fmt.Errorf("putting lookups back: %w", err)
		}
		st.GaveUp = reason
		SaveState(st)
		FlushCache()
		if o.GaveUp != nil {
			o.GaveUp(reason)
		}
		return nil
	}
	if noteStart(&st, time.Now()) {
		return giveUp("it kept stopping")
	}
	SaveState(st)
	// For testing the safety net: with this file in place (only an administrator can put it there), the filter
	// crashes as it starts, so the system restarts it until it gives up.
	if _, err := os.Stat(filepath.Join(Dir(), "crash-test")); err == nil {
		panic("crash test")
	}

	rules, err := o.Rules()
	if err != nil {
		return giveUp("its lists couldn't be read: " + err.Error())
	}
	pc, ln, err := Listen(st.Addr)
	if err != nil {
		return giveUp(fmt.Sprintf("something else on this computer answers lookups at %s", st.Addr))
	}
	ups := &upstreams{list: discoverUpstreams(st)}
	srv := &Server{Version: o.Version, Upstreams: ups.get, Tally: o.Tally}
	srv.SetRules(rules)
	srv.SetAllowed(LoadAllowed())

	os.Remove(SocketPath())
	ctl, err := net.Listen("unix", SocketPath())
	if err == nil {
		os.Chmod(SocketPath(), 0o660)
		if g := socketGroup(); g >= 0 {
			os.Chown(SocketPath(), 0, g)
		}
	} else {
		logf("control socket: %v", err)
	}
	logf("started %s: %d entries, DNS %s", o.Version, rules.Size(), strings.Join(ups.get(), " "))

	var addMu sync.Mutex
	var wrote atomic.Value // fileTimes after add wrote the learned file itself: no need to read everything again
	wrote.Store([2]int64{})
	add := func(names []string) []string {
		addMu.Lock()
		defer addMu.Unlock()
		cur := srv.Rules()
		al := srv.Allowed()
		var added []string
		for _, raw := range names {
			if _, ok := al.Until(clean(raw), time.Now()); ok {
				continue // unblocked by someone: never added back by live
			}
			if h := clean(raw); h != "" && !cur.protected[h] {
				if b, _ := cur.Blocked(h); !b && !contains(added, h) {
					added = append(added, h)
				}
			}
		}
		if len(added) == 0 {
			return nil
		}
		f, err := os.OpenFile(filepath.Join(Dir(), LearnedFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintln(f, strings.Join(added, "\n"))
			f.Close()
		}
		wrote.Store(fileTimes())
		srv.SetRules(cur.WithLearned(added))
		for _, h := range added {
			srv.Publish(Event{Kind: "added", Name: h})
		}
		FlushCache() // the Mac may remember the old answer for a while
		return added
	}

	// allow unblocks a name until a time (0: for good), or blocks it again (until < 0).
	var allowedTime atomic.Int64 // the allowed file's time after allow wrote it itself
	allow := func(name string, until int64) {
		name = CleanName(name)
		if name == "" {
			return
		}
		addMu.Lock()
		defer addMu.Unlock()
		a := LoadAllowed()
		if until < 0 {
			for n := range a {
				if n == name || strings.HasSuffix(n, "."+name) {
					delete(a, n)
				}
			}
		} else {
			a[name] = until
		}
		if err := SaveAllowed(a); err != nil {
			logf("saving the unblocked sites: %v", err)
		}
		allowedTime.Store(modTime(AllowedPath()))
		srv.SetAllowed(a)
		FlushCache() // before saying it's done, so a reload right after already gets the new answer
		if until < 0 {
			srv.Publish(Event{Kind: "unallowed", Name: name})
		} else {
			srv.recent.forget(name)
			srv.Publish(Event{Kind: "allowed", Name: name, Until: until})
		}
	}

	done := make(chan struct{})
	go func() { srv.Serve(pc, ln); close(done) }()
	if ctl != nil {
		go serveControl(ctl, srv, add, allow)
	}
	if st.Page {
		pageCtx, stopPage := context.WithCancel(context.Background())
		defer stopPage()
		if err := startPage(pageCtx, srv, allow, o.Describe); err != nil {
			logf("block page: %v; blocked names get 0.0.0.0 instead", err) // blocking goes on without the page
		} else {
			srv.SetPage(net.ParseIP(PageAddr))
			logf("block page on %s", PageAddr)
		}
	}
	allowedSeen := modTime(AllowedPath())

	started := time.Now()
	day := started.Format("2006-01-02")
	var base [3]int64 // counts at the start of the day
	hours, counted := make([]int64, 24), int64(0)
	writeStatus := func() {
		now := time.Now()
		if d := now.Format("2006-01-02"); d != day {
			day = d
			base = [3]int64{srv.Lookups.Load(), srv.Blocked.Load(), srv.Failures.Load()}
			hours, counted = make([]int64, 24), base[1]
		}
		blocked := srv.Blocked.Load()
		hours[now.Hour()] += blocked - counted
		counted = blocked
		r := srv.Rules()
		s := Status{Version: o.Version, Started: started.Unix(), Updated: now.Unix(), Day: day,
			Lookups: srv.Lookups.Load() - base[0], Blocked: blocked - base[1], Hours: hours, Failures: srv.Failures.Load() - base[2],
			Rules: r.Size(), Scams: r.Count(WhyScam), Learned: len(r.learned), Upstreams: ups.get()}
		if o.Tally != nil { // the same numbers as live and the menu, and they last through a restart
			s.Lookups, s.Blocked, s.Through, s.Hours = o.Tally.Counts()
			o.Tally.Save(Dir())
		}
		saveStatus(s)
	}
	writeStatus()

	// rediscover finds the network's DNS servers again: every 15 s, and as soon as lookups start failing (the
	// computer moved to another network, say). It reads the saved settings afresh, as block on may have changed them.
	rediscover := func() {
		if cur, ok := LoadState(); ok {
			st = cur
		}
		if list := discoverUpstreams(st); len(list) > 0 {
			if changed := ups.set(list); changed {
				logf("DNS now %s", strings.Join(list, " "))
				st.Upstreams = list
				SaveState(st)
			}
		}
	}
	lastFail := srv.Failures.Load()
	mtimes := fileTimes()
	refresh := time.NewTicker(15 * time.Second)
	reload := time.NewTicker(2 * time.Second)
	defer refresh.Stop()
	defer reload.Stop()
	today := time.Now().Format("2006-01-02")
	for {
		select {
		case <-ctx.Done():
			pc.Close()
			ln.Close()
			if ctl != nil {
				ctl.Close()
				os.Remove(SocketPath())
			}
			<-done
			writeStatus()
			logf("stopped")
			return nil
		case <-refresh.C:
			rediscover()
			writeStatus()
			if d := time.Now().Format("2006-01-02"); d != today { // whoever is looking starts the new day too
				today = d
				srv.Publish(Event{Kind: "day"})
			}
		case <-reload.C:
			if m := modTime(AllowedPath()); m != allowedSeen {
				allowedSeen = m
				if m != allowedTime.Load() { // changed by someone else (privatize allow, when the filter was off)
					srv.SetAllowed(LoadAllowed())
					FlushCache()
				}
			}
			if f := srv.Failures.Load(); f != lastFail {
				lastFail = f
				rediscover()
			}
			if m := fileTimes(); m != mtimes {
				mtimes = m
				if m == wrote.Load().([2]int64) {
					continue
				}
				addMu.Lock()
				if r, err := o.Rules(); err == nil {
					srv.SetRules(r)
					logf("lists read again: %d entries", r.Size())
				}
				addMu.Unlock()
			}
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// fileTimes is when the scam list and the learned addresses last changed, to read them again.
func fileTimes() [2]int64 {
	var t [2]int64
	for i, n := range []string{ScamsFile, LearnedFile} {
		if fi, err := os.Stat(filepath.Join(Dir(), n)); err == nil {
			t[i] = fi.ModTime().UnixNano() + fi.Size()
		}
	}
	return t
}

// modTime is when a file last changed (and its size), 0 when there's none.
func modTime(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.ModTime().UnixNano() + fi.Size()
}

// serveControl gives each connection the events, as JSON lines, and takes lines from it: "add <name>...",
// "allow <until> <name>" (Unix seconds, 0 for good), "unallow <name>", "recent", answered with a "recent" event
// listing the names blocked lately, and "today", answered with a "today" event holding today's counts.
func serveControl(ln net.Listener, srv *Server, add func([]string) []string, allow func(string, int64)) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			events, cancel := srv.Subscribe()
			defer cancel()
			gone := make(chan struct{})
			replies := make(chan []byte, 4)
			go func() {
				defer close(gone)
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					f := strings.Fields(sc.Text())
					switch {
					case len(f) > 1 && f[0] == "add":
						add(f[1:])
					case len(f) == 3 && f[0] == "allow":
						if until, err := strconv.ParseInt(f[1], 10, 64); err == nil && until >= 0 {
							allow(f[2], until)
						}
					case len(f) == 2 && f[0] == "unallow":
						allow(f[1], -1)
					case len(f) == 1 && f[0] == "recent":
						if b, err := json.Marshal(Event{Kind: "recent", Time: time.Now().UnixMilli(), Recent: srv.Recent()}); err == nil {
							select {
							case replies <- append(b, '\n'):
							default:
							}
						}
					case len(f) == 1 && f[0] == "today" && srv.Tally != nil:
						if b, err := json.Marshal(Event{Kind: "today", Time: time.Now().UnixMilli(), Today: srv.Tally.Today()}); err == nil {
							select {
							case replies <- append(b, '\n'):
							default:
							}
						}
					}
				}
			}()
			for {
				select {
				case b := <-replies:
					c.SetWriteDeadline(time.Now().Add(5 * time.Second))
					if _, err := c.Write(b); err != nil {
						return
					}
				case b := <-events:
					c.SetWriteDeadline(time.Now().Add(5 * time.Second))
					if _, err := c.Write(b); err != nil {
						return
					}
				case <-gone:
					return
				}
			}
		}()
	}
}

// upstreams holds the DNS servers lookups are passed on to.
type upstreams struct {
	mu   sync.Mutex
	list []string
}

func (u *upstreams) get() []string { u.mu.Lock(); defer u.mu.Unlock(); return u.list }

func (u *upstreams) set(list []string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if strings.Join(list, " ") == strings.Join(u.list, " ") {
		return false
	}
	u.list = list
	return true
}

// toUpstreams turns DNS server addresses into "ip:53", leaving out this computer's own (the filter itself, or
// systemd-resolved, which would send lookups round in a circle).
func toUpstreams(ips []string) []string {
	var out []string
	for _, ip := range ips {
		ip = strings.TrimSpace(ip)
		host, zone, _ := strings.Cut(ip, "%")
		a := net.ParseIP(host)
		if a == nil || a.IsLoopback() || a.IsUnspecified() {
			continue
		}
		if zone != "" {
			host += "%" + zone
		}
		u := net.JoinHostPort(host, "53")
		if !contains(out, u) {
			out = append(out, u)
		}
	}
	return out
}
