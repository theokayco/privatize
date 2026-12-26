package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/signal"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/hosts"
	"github.com/theokayco/privatize/cli/internal/logs"
)

// liveSource feeds the live screen: this computer's lookups, a DNS log, or the demo.
type liveSource struct {
	label  string
	idle   string // what to say while nothing has arrived
	events chan logs.Event
	failed chan error
	stop   func()
	today  chan counted // what's been counted in the background: when it opens, and again each new day
}

func (a *App) live(args []string) int {
	f := a.newFlags("live", "live [log-file] [--demo]",
		`Shows the companies this computer tries to reach, as it happens: how many tracking requests, to whom, and which
addresses. Nothing is sent anywhere. To block them, run: privatize block on

With blocking on, live shows what's blocked and what still gets through, and blocks what gets through right
away by adding it to the block. It also finds data collectors hiding under a site's own address (a site's
metrics.example.com that leads to Adobe, say) and blocks them too. Addresses that only look like tracking are
marked, and b blocks them. Undo it all with: privatize block off

Live can carry on where it was: privatize offers to keep a small counter running, as the Privatize app keeps
running, so the numbers are today's and not only since live opened. See: privatize count --help

With the Privatize filter on (privatize block on, on a Mac or Linux), live reads every lookup from the
filter: no password, and it sees exactly what's blocked. Otherwise it runs tcpdump as administrator to see
lookups, so it asks for your password; tcpdump is told to watch address lookups (DNS, port 53) and nothing
else, and the rest of privatize runs as you.

Give a DNS log (Pi-hole, AdGuard Home, dnsmasq, BIND, Unbound) to watch a whole home instead. That needs no
password if you can read the file. --demo plays made-up traffic.

Lookups that a browser or app encrypts itself (DNS over HTTPS) can't be seen here.`,
		`  privatize live
  privatize live /var/log/pihole/pihole.log
  privatize live --demo`)
	demo := f.Bool("demo", false, "play made-up traffic, to see how it looks")
	format := f.String("format", "auto", "log format: auto, pihole, dnsmasq, adguard, bind, unbound, csv, plain, text")
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	if len(pos) > 1 || (*demo && len(pos) > 0) {
		return a.usageError("live", "give at most one log file, or --demo")
	}
	fm, err := logs.ParseFormat(*format)
	if err != nil {
		return a.usageError("live", err.Error())
	}
	if !liveSupported {
		return a.usageError("live", "this needs macOS or Linux for now; `privatize scan` reads a DNS log on "+runtime.GOOS)
	}
	if !a.InIsTTY || !a.OutIsTTY {
		return a.usageError("live", "this draws on the screen, so it needs a terminal; `privatize watch` prints lines instead")
	}
	ix, _, code := a.index("live")
	if code >= 0 {
		return code
	}
	ctx, cancel := signal.NotifyContext(a.ctx, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()

	var src *liveSource
	switch {
	case *demo:
		src = demoSource(ctx)
	case len(pos) == 1:
		src, err = logSource(ctx, pos[0], fm, a.Now())
	default:
		src, err = a.captureSource(ctx)
	}
	if err != nil {
		return a.fail("live", err)
	}
	defer src.stop()

	v := newLiveView(ix, src.label, src.idle, a.Color, a.Now())
	if !*demo && len(pos) == 0 {
		v.here = true
		on, names := a.blockingNow()
		v.setBlocking(on, names, a.blockedSet())
		a.noteApp(v)
		select {
		case c := <-src.today:
			v.carryOn(c)
		default:
		}
		if on && !a.appBlocks() {
			a.startLiveBlocker(ctx) // now, while sudo still remembers the password
		}
	}
	switch os.Getenv("TERM") {
	case "linux", "vt100", "vt220", "ansi": // a plain console keeps its own colours
	default:
		v.panel = a.Color
		v.art = v.panel && a.artReady()
	}
	runErr := a.liveLoop(ctx, src, v)
	src.stop()
	a.stopLiveBlocker()
	fmt.Fprintln(a.Out, v.goodbye(a.Now()))
	if runErr != nil {
		return a.fail("live", runErr)
	}
	return ExitOK
}

// liveLoop owns the screen until the person quits, the source fails, or the process is told to stop.
func (a *App) liveLoop(ctx context.Context, src *liveSource, v *liveView) error {
	restore, err := rawTerminal()
	if err != nil {
		return err
	}
	io.WriteString(a.Out, "\x1b[?1049h\x1b[?25l\x1b[2J")
	defer func() {
		io.WriteString(a.Out, "\x1b[?25h\x1b[?1049l")
		restore()
	}()
	keys := make(chan string, 16)
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() { readKeys(a.In, keys, done); close(stopped) }()
	// Before the terminal is put back, the reader stops: one left waiting would take the next key press away from
	// the menu (or the password prompt) that comes after live.
	defer func() {
		close(done)
		select {
		case <-stopped:
		case <-time.After(time.Second):
		}
	}()
	tick := time.NewTicker(80 * time.Millisecond)
	defer tick.Stop()
	last, lw, lh := "", 0, 0
	checked := a.Now()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-src.failed:
			return err
		case c := <-src.today:
			v.carryOn(c)
		case e := <-src.events:
			v.add(e, a.Now())
		case h := <-a.blockerAdded():
			v.confirm(h)
		case k := <-keys:
			if v.key(k) {
				return nil
			}
		case <-tick.C:
			w, h := terminalSize()
			if w != lw || h != lh {
				last, lw, lh = "", w, h
				io.WriteString(a.Out, "\x1b[2J")
			}
			now := a.Now()
			if v.here && now.Sub(checked) >= 2*time.Second { // blocking turned on or off in another window
				checked = now
				on, names := a.blockingNow()
				v.setBlocking(on, names, a.blockedSet())
				a.noteApp(v)
				v.allowed = filter.LoadAllowed()
			}
			for _, h := range v.unblocks {
				file := a.HostsFile
				if file == "" {
					file = hosts.DefaultPath()
				}
				err := a.changeAllowed(h, now.Add(time.Hour), false, file, false) // no waiting: live keeps drawing
				var root rootNeeded
				switch {
				case errors.As(err, &root):
					v.flash = "To unblock it: privatize allow " + h
				case err != nil:
					v.flash = "Couldn't unblock " + h
				default:
					v.flash = "Unblocked " + h + " for 1 hour"
				}
				v.flashUntil = now.Add(8 * time.Second)
			}
			v.unblocks = nil
			if len(v.pending) > 0 {
				if note := a.sendToBlocker(ctx, v.pending); note != "" {
					v.addNote = note
				}
				v.pending = nil
			}
			v.step(now)
			frame := strings.Join(v.dress(v.frame(w, h, now), w), "\x1b[K\r\n")
			if frame != last {
				// The two ?2026 marks ask the terminal to show the frame in one go, so nothing flickers.
				io.WriteString(a.Out, "\x1b[?2026h\x1b[H"+frame+"\x1b[K\x1b[J\x1b[?2026l")
				last = frame
			}
		}
	}
}

// readKeys turns bytes from the terminal into key names, until done. The terminal is set to give up a read after a
// tenth of a second without a key (rawTerminal), so it notices done in time.
func readKeys(r io.Reader, out chan<- string, done <-chan struct{}) {
	buf := make([]byte, 64)
	for {
		select {
		case <-done:
			return
		default:
		}
		began := time.Now()
		nr, err := r.Read(buf)
		for _, k := range keyNames(string(buf[:nr])) {
			select {
			case out <- k:
			case <-done:
				return
			}
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return
		}
		if nr == 0 && time.Since(began) < 50*time.Millisecond { // no wait at all: the terminal went away
			time.Sleep(100 * time.Millisecond)
		}
	}
}

// keyNames splits what one read gave, which can hold several quick presses.
func keyNames(s string) []string {
	var out []string
	for s != "" {
		if s[0] != 0x1b {
			out = append(out, strings.ToLower(s[:1]))
			s = s[1:]
			continue
		}
		if len(s) < 3 || (s[1] != '[' && s[1] != 'O') {
			return append(out, "esc")
		}
		end := 2
		for end < len(s)-1 && (s[end] < 0x40 || s[end] > 0x7e) {
			end++
		}
		switch s[end] {
		case 'A':
			out = append(out, "up")
		case 'B':
			out = append(out, "down")
		}
		s = s[end+1:]
	}
	return out
}

// ---------------------------------------------------------------------------------------------------------------
// This computer

// tcpdump prints a question as "… 4321+ [1au] A? graph.facebook.com. (47)".
var reTcpdumpQuery = regexp.MustCompile(`\s([A-Za-z0-9]+)\? ([A-Za-z0-9_.-]+)\.\s+\(`)

// With -v an answer names each record's owner: "… 1 2/0/0 metrics.site.com. CNAME site.com.ssl.sc.omtrdc.net., …".
var reTcpdumpCNAME = regexp.MustCompile(`([A-Za-z0-9_.-]+)\. CNAME ([A-Za-z0-9_.-]+)\.`)

// parseTcpdump reads one line of tcpdump's output: a question, or an answer that points one name at another. The
// answers are how live sees a data collector hiding under a site's own address (metrics.site.com run by Adobe).
func parseTcpdump(line string, now time.Time) (logs.Event, bool) {
	if strings.Contains(line, " CNAME ") {
		pairs := reTcpdumpCNAME.FindAllStringSubmatch(line, 8)
		if len(pairs) == 0 {
			return logs.Event{}, false
		}
		e := logs.Event{Time: now, Host: strings.ToLower(pairs[0][1])}
		for _, p := range pairs {
			e.Aliases = append(e.Aliases, strings.ToLower(p[2]))
		}
		return e, true
	}
	m := reTcpdumpQuery.FindStringSubmatch(line)
	if m == nil || m[1] == "PTR" || m[1] == "SOA" || !strings.Contains(m[2], ".") {
		return logs.Event{}, false
	}
	h := strings.ToLower(m[2])
	if strings.HasSuffix(h, ".arpa") || strings.HasSuffix(h, ".local") {
		return logs.Event{}, false
	}
	return logs.Event{Time: now, Host: h, Type: m[1]}, true
}

// blockingNow reads whether privatize block is on, and for how many addresses. It reads the hosts file again only
// when the file changed, since it can be large.
func (a *App) blockingNow() (bool, int) {
	if a.HostsFile == "" && appBlocking() { // the Privatize app blocks: live counts what its lists cover
		if a.appRules == nil {
			if r, err := filterRules(); err == nil {
				a.appRules = r
			}
		}
		names := 0
		if a.appRules != nil {
			names = a.appRules.Size()
		}
		a.blockSeen = &blockSeen{on: true, names: names, app: true}
		return true, names
	}
	if a.HostsFile == "" {
		if on, entries, ok := filterBlocking(); ok {
			a.blockSeen = &blockSeen{on: on, names: entries}
			return on, entries
		}
	}
	path := a.hostsFile()
	fi, err := os.Stat(path)
	if err != nil {
		return false, 0
	}
	if a.blockSeen != nil && a.blockSeen.path == path && fi.ModTime().Equal(a.blockSeen.mod) && fi.Size() == a.blockSeen.size {
		return a.blockSeen.on, a.blockSeen.names
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return false, 0
	}
	info, on := hosts.Read(content)
	a.blockSeen = &blockSeen{path: path, mod: fi.ModTime(), size: fi.Size(), on: on, names: info.Names}
	if on {
		names := hosts.Names(content)
		a.blockSeen.set = make(map[string]bool, len(names))
		for _, h := range names {
			a.blockSeen.set[h] = true
		}
	}
	return on, info.Names
}

type blockSeen struct {
	path  string
	mod   time.Time
	size  int64
	on    bool
	names int
	set   map[string]bool // the blocked names, when on
	app   bool            // the Privatize app blocks, not privatize
}

// noteApp tells the view whether the Privatize app is what blocks: then what its lists cover counts as blocked, and
// live doesn't try to add to the block itself.
func (a *App) noteApp(v *liveView) {
	if a.blockSeen != nil && a.blockSeen.app && a.appRules != nil {
		rules := a.appRules
		v.appMatch = func(host string) bool { b, _ := rules.Blocked(host); return b }
		v.addNote = appNote
		return
	}
	if v.appMatch != nil {
		v.appMatch = nil
		if v.addNote == appNote {
			v.addNote = ""
		}
	}
}

// appBlocks says whether the Privatize app was what blocked, when live last looked.
func (a *App) appBlocks() bool { return a.blockSeen != nil && a.blockSeen.app }

// blockedSet is the names blocking stops now, read with blockingNow.
func (a *App) blockedSet() map[string]bool {
	if a.blockSeen == nil {
		return nil
	}
	return a.blockSeen.set
}

func thisComputer() string {
	if runtime.GOOS == "darwin" {
		return "This Mac"
	}
	return "This computer"
}

// tcpdumpAt is only for a test build (-ldflags -X).
var tcpdumpAt string

func tcpdumpPath() string {
	for _, p := range []string{tcpdumpAt, "/usr/sbin/tcpdump", "/usr/bin/tcpdump", "/sbin/tcpdump"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// captureArgs: address lookups and nothing else. Questions and answers: -v names the owner of each answer, which shows
// where an address really points.
func captureArgs() []string {
	iface := "any"
	if runtime.GOOS == "darwin" {
		iface = "all" // includes tunnels, so it also works behind a VPN
	}
	return []string{"-l", "-n", "-p", "-v", "-i", iface, "port 53"}
}

func (a *App) captureSource(ctx context.Context) (*liveSource, error) {
	if _, on := filter.Active(); on && filter.Running() {
		src, err := a.filterSource(ctx)
		if err == nil {
			return src, nil
		}
		if errors.Is(err, errNoPassword) {
			return nil, err // asked once already
		}
	} else if a.keepCounting(ctx) {
		if src, err := a.counterSource(ctx); err == nil || errors.Is(err, errNoPassword) {
			return src, err
		}
	}
	path := tcpdumpPath()
	if path == "" {
		return nil, errors.New("tcpdump isn't installed. Install it (for example `sudo apt install tcpdump`), or give a DNS log: `privatize live <log-file>`")
	}
	if os.Geteuid() != 0 {
		fmt.Fprintf(a.Out, "%s\n\n", a.bold("See the companies "+strings.ToLower(thisComputer()[:1])+thisComputer()[1:]+" tries to reach, live."))
		if on, _ := a.blockingNow(); on && a.appBlocks() {
			fmt.Fprintf(a.Out, "The Privatize app is blocking on %s, so live shows what it blocks.\n\n", thisComputerInText())
			fmt.Fprintf(a.Out, "To see address lookups, live runs %s, which needs your password. It watches\nlookups and nothing else: nothing is changed, saved or sent.\n\n", path)
		} else if on, names := a.blockingNow(); on {
			fmt.Fprintf(a.Out, "This needs your password, to run %s, which will watch address lookups and\nnothing else, and to block any data collector that still gets through. Nothing is sent anywhere.\n\n", path)
			fmt.Fprintf(a.Out, "Blocking is on, so %s never leave %s.\n\n", n(names, "blocked address", "blocked addresses"), thisComputerInText())
		} else {
			fmt.Fprintf(a.Out, "This needs your password, for one thing: to run %s, which will watch\naddress lookups and nothing else. Live changes nothing, and nothing is saved or sent.\n\n", path)
		}
		if err := sudoLogin(ctx); err != nil {
			return nil, errors.New("it can't see lookups without an administrator's password. `privatize live --demo` shows how it looks")
		}
	}
	out, stop, exited, err := startCapture(path, captureArgs()...)
	if err != nil {
		return nil, err
	}
	s := &liveSource{label: thisComputer(), idle: "Listening. Open an app or a website.", events: make(chan logs.Event, 1024), failed: make(chan error, 1), stop: stop}
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		for sc.Scan() {
			if e, ok := parseTcpdump(sc.Text(), time.Now()); ok {
				select {
				case s.events <- e:
				case <-ctx.Done():
					return
				}
			}
		}
		if msg := exited(); msg != "" {
			s.failed <- errors.New("tcpdump stopped: " + msg)
		} else {
			s.failed <- errors.New("tcpdump stopped")
		}
	}()
	return s, nil
}

// ---------------------------------------------------------------------------------------------------------------
// A DNS log

func logSource(ctx context.Context, path string, fm logs.Format, now time.Time) (*liveSource, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if fm == "" {
		head := make([]byte, 64*1024)
		nr, _ := io.ReadFull(file, head)
		if fm = logs.DetectBytes(head[:nr]); nr == 0 {
			fm = logs.Dnsmasq
		}
	}
	offset, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		file.Close()
		return nil, err
	}
	s := &liveSource{label: fm.Label(path), idle: "Waiting for new lines in the log.", events: make(chan logs.Event, 1024), failed: make(chan error, 1), stop: func() {}}
	p := logs.NewParser(fm, now)
	if fm == logs.CSV {
		head := make([]byte, 64*1024)
		nr, _ := file.ReadAt(head, 0)
		p.Prime(head[:nr])
	}
	go func() {
		defer func() { file.Close() }()
		partial := ""
		buf := make([]byte, 64*1024)
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(200 * time.Millisecond):
			}
			// Rotated or emptied: start again from the top of the new file.
			if st, err := os.Stat(path); err == nil {
				if cur, _ := file.Stat(); cur != nil && !os.SameFile(st, cur) {
					if nf, err := os.Open(path); err == nil {
						file.Close()
						file, offset, partial = nf, 0, ""
					}
				} else if st.Size() < offset {
					offset, partial = 0, ""
				}
			}
			for {
				nr, err := file.ReadAt(buf, offset)
				offset += int64(nr)
				lines := strings.Split(partial+string(buf[:nr]), "\n")
				partial = lines[len(lines)-1]
				for _, l := range lines[:len(lines)-1] {
					for _, e := range p.Line(l) {
						e.Time = time.Now()
						select {
						case s.events <- e:
						case <-ctx.Done():
							return
						}
					}
				}
				if err != nil || nr == 0 {
					break
				}
			}
		}
	}()
	return s, nil
}

// ---------------------------------------------------------------------------------------------------------------
// The demo

// demoVisits are made-up moments: an app or page opens and asks for several addresses at once.
var demoVisits = [][]string{
	{"www.apple.com", "gateway.icloud.com", "p42-contacts.icloud.com", "app-measurement.com"},
	{"news.example.com", "cdn.news.example.com", "img.news.example.com", "fonts.gstatic.com", "securepubads.g.doubleclick.net", "sb.scorecardresearch.com", "www.google-analytics.com", "static.criteo.net", "connect.facebook.net"},
	{"shop.example.com", "images.shop.example.com", "js.stripe.com", "connect.facebook.net", "analytics.tiktok.com", "ct.pinterest.com", "bat.bing.com"},
	{"game.example.com", "assets.game.example.com", "unityads.unity3d.com", "app.appsflyer.com", "ms.applovin.com", "graph.facebook.com"},
	{"github.com", "api.github.com", "avatars.githubusercontent.com", "github.githubassets.com"},
	{"video.example.com", "cdn1.video.example.com", "cdn2.video.example.com", "tr.snapchat.com", "api.amplitude.com"},
	{"weather.example.com", "tiles.weather.example.com", "ad.doubleclick.net", "app-measurement.com", "api.branch.io"},
	{"time.apple.com", "ocsp.apple.com", "configuration.apple.com"},
	{"mail.example.com", "imap.mail.example.com", "calendar.example.com"},
	{"music.example.com", "audio.music.example.com", "covers.music.example.com", "api.mixpanel.com"},
	{"travel.example.com", "maps.travel.example.com", "photos.travel.example.com", "www.google-analytics.com", "static.hotjar.com", "px.ads.linkedin.com"},
	{"docs.example.com", "sync.docs.example.com", "files.docs.example.com"},
}

func demoSource(ctx context.Context) *liveSource {
	s := &liveSource{label: "Demo, made-up traffic", idle: "Starting.", events: make(chan logs.Event, 64), failed: make(chan error, 1), stop: func() {}}
	go func() {
		r := rand.New(rand.NewSource(7))
		for {
			for _, h := range demoVisits[r.Intn(len(demoVisits))] {
				select {
				case s.events <- logs.Event{Time: time.Now(), Host: h}:
				case <-ctx.Done():
					return
				}
				time.Sleep(time.Duration(40+r.Intn(260)) * time.Millisecond)
			}
			time.Sleep(time.Duration(300+r.Intn(1600)) * time.Millisecond)
		}
	}()
	return s
}
