package cli

import (
	"fmt"
	"github.com/theokayco/privatize/cli/internal/filter"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/logs"
	"github.com/theokayco/privatize/cli/internal/lookup"
)

const (
	liveMaxWidth = 116
	liveWide     = 96 // from here "Just now" sits beside the ranking, not under it
	liveAgain    = 2 * time.Second
	liveBuckets  = 120
)

// liveCompany is one row of the ranking.
type liveCompany struct {
	key     string
	sum     *lookup.CompanySummary
	count   int // blocked and not
	blocked int
	shown   float64 // the bar's length on its way to count
	last    time.Time
	hosts   map[string]int
	// lastBlocked is the company's address blocked most recently, what u unblocks with the company picked.
	lastBlocked string
}

type liveEvent struct {
	at         time.Time
	host, name string
	scam       bool
	status     string // one of the st… below, "" when blocking isn't on here
}

// What became of a request, shown at the end of its line in Just now.
const (
	stBlocked   = "blocked"   // on the block list: answered on this computer, nothing sent
	stThrough   = "through"   // a data collector that isn't blocked yet
	stAdded     = "added"     // got through once, and live has blocked it since
	stDisguised = "disguised" // a site's own address that leads to a data collector
	stSuspect   = "suspect"   // not on any list, but its name says tracking
	stAllowed   = "allowed"   // unblocked by you (privatize allow, or u here)
)

// liveView is what the live screen knows and how it draws it. It touches no terminal, so tests can look at it.
type liveView struct {
	ix          *lookup.Index
	label, idle string
	color       bool
	began       time.Time

	lookups, tracking, scam int
	shown                   float64 // the big number on its way to tracking
	companies               map[string]*liveCompany
	recent                  []liveEvent          // newest first
	asked                   map[string]time.Time // when an address was last asked for, by device
	bucket                  [liveBuckets]int     // tracking requests per half second
	bucketAt                int64
	cache                   map[string]lookup.Result

	paused   bool
	waiting  []logs.Event // arrived while paused
	selected string       // key of the company opened with the arrows

	// here is true when live watches this computer, whose hosts file may be blocking. A blocked name is answered on
	// the computer itself and never reaches the network, so it can't show up here: with blocking on, what live sees
	// is what got through.
	here     bool
	blocking bool
	blocked  int             // addresses in the hosts file's Privatize section
	set      map[string]bool // those addresses

	// With blocking on, what's blocked shows up too: a blocked address is answered on this computer, but browsers
	// also ask for its HTTPS record, which goes out and so can be seen. Not every app does, so live sees only some.
	stopped     int             // blocked requests live saw
	caught      int             // addresses live blocked because they got through
	added       map[string]bool // those addresses
	asking      map[string]bool // sent to the blocker, not added yet
	pending     []string        // for the blocker, sent by the loop
	addNote     string          // why new ones can't be blocked, when they can't
	allowed     filter.Allowed  // sites unblocked with privatize allow: live never blocks them again
	lastBlocked string          // the address blocked most recently, what u unblocks
	unblocks    []string        // for the loop to unblock (u)
	flash       string          // a note in the footer for a few seconds
	flashUntil  time.Time
	disguised   map[string]*lookup.CompanySummary // a site's own address → the data collector it leads to
	suspects    map[string]bool                   // looked like tracking, not blocked yet
	appMatch    func(string) bool                 // what the Privatize app blocks, when it's the one blocking

	panel bool // drawn on the menu's own colours
	art   bool // with our font

	// Carried on from what's counted in the background (tally.go).
	resumed bool
	day     string  // the day it counts
	seenTo  int64   // lookups up to here are in it already, Unix milliseconds
	hours   []int64 // the headline number, by the hour
	before  totals  // everything up to last night
}

func (v *liveView) setBlocking(on bool, names int, set map[string]bool) {
	v.blocking, v.blocked, v.set = on, names, set
}

// isBlocked says whether blocking on this computer stops host now.
func (v *liveView) isBlocked(host string) bool {
	return v.blockingHere() && (v.set[host] || v.added[host] || (v.appMatch != nil && v.appMatch(host)))
}

// blockingHere is blocking that live should mention: on, on the computer it watches.
func (v *liveView) blockingHere() bool { return v.here && v.blocking }

func thisComputerInText() string {
	return strings.ToLower(thisComputer()[:1]) + thisComputer()[1:]
}

func newLiveView(ix *lookup.Index, label, idle string, color bool, now time.Time) *liveView {
	return &liveView{ix: ix, label: label, idle: idle, color: color, began: now, companies: map[string]*liveCompany{},
		asked: map[string]time.Time{}, cache: map[string]lookup.Result{}, bucketAt: halfSecond(now),
		added: map[string]bool{}, asking: map[string]bool{}, disguised: map[string]*lookup.CompanySummary{},
		suspects: map[string]bool{}}
}

func halfSecond(t time.Time) int64 { return t.UnixMilli() / 500 }

// again says whether key was seen within two seconds, and remembers it.
func (v *liveView) again(key string, at time.Time) bool {
	if t, ok := v.asked[key]; ok && at.Sub(t) < liveAgain {
		return true
	}
	if len(v.asked) > 5000 {
		for k, t := range v.asked {
			if at.Sub(t) >= liveAgain {
				delete(v.asked, k)
			}
		}
	}
	v.asked[key] = at
	return false
}

func (v *liveView) resolve(host string) lookup.Result {
	r, ok := v.cache[host]
	if !ok {
		if len(v.cache) > 50000 {
			v.cache = map[string]lookup.Result{}
		}
		r = v.ix.Resolve(host)
		v.cache[host] = r
	}
	return r
}

// add counts one lookup. The same address asked again within two seconds is one request: computers ask for IPv4,
// IPv6 and HTTPS records separately, and a VPN repeats the question outside the tunnel.
func (v *liveView) add(e logs.Event, now time.Time) {
	if v.resumed && !e.Time.IsZero() && e.Time.UnixMilli() <= v.seenTo {
		return
	}
	if v.paused {
		if len(v.waiting) < 20000 {
			v.waiting = append(v.waiting, e)
		}
		return
	}
	at := e.Time
	if at.IsZero() {
		at = now
	}
	if len(e.Aliases) > 0 {
		v.answer(e, at)
		return
	}
	if v.again(e.Client+" "+strings.ToLower(e.Host), at) {
		return
	}
	r := v.resolve(e.Host)
	if r.Error != "" {
		return
	}
	v.lookups++
	if v.hours != nil {
		was := v.headline()
		defer func() { v.hours[at.Local().Hour()] += int64(v.headline() - was) }()
	}
	_, allowedHere := v.allowed.Until(r.Host, at)
	blocked := !allowedHere && (v.isBlocked(r.Host) || (v.blockingHere() && e.Blocked))
	status := ""
	if blocked {
		status = stBlocked
		v.lastBlocked = r.Host
	} else if allowedHere && v.blockingHere() {
		status = stAllowed
	}
	switch {
	case r.Kind == "scam":
		v.scam++
		v.push(liveEvent{at: at, host: r.Host, name: "On a scam list", scam: true, status: status})
	case r.Kind == "data_collector" && r.Company != nil:
		v.count(r.Company, r.Host, at, blocked)
		if !blocked && !allowedHere && v.blockingHere() {
			status = stThrough
			v.block(r.Host)
		}
		v.push(liveEvent{at: at, host: r.Host, name: r.Company.Name, status: status})
	case v.disguised[r.Host] != nil:
		c := v.disguised[r.Host]
		v.count(c, r.Host, at, blocked)
		if !blocked {
			status = stDisguised
		}
		v.push(liveEvent{at: at, host: r.Host, name: c.Name, status: status})
	case blocked: // on the block list, though not a data collector by our map: one live found, or the owner added
		v.stopped++
		v.push(liveEvent{at: at, host: r.Host, name: "Blocked by you", status: stBlocked})
	case r.Kind == "unlisted" && (r.Company == nil || r.Company.Fallback) && looksLikeTracking(r.Host):
		if !v.suspects[r.Host] {
			v.suspects[r.Host] = true
		}
		v.push(liveEvent{at: at, host: r.Host, name: "Not on our lists", status: stSuspect})
	}
}

// answer looks at where an address points. A site's own address that leads to a data collector (metrics.site.com
// to Adobe's omtrdc.net, say) is that data collector in disguise: no list can know every site's addresses.
func (v *liveView) answer(e logs.Event, at time.Time) {
	r := v.resolve(e.Host)
	if r.Error != "" || r.Kind != "unlisted" || v.disguised[r.Host] != nil || v.again("= "+r.Host, at) {
		return
	}
	for _, alias := range e.Aliases {
		t := v.resolve(alias)
		if t.Kind != "data_collector" || t.Company == nil {
			continue
		}
		v.disguised[r.Host] = t.Company
		delete(v.suspects, r.Host)
		kept := v.recent[:0]
		for _, old := range v.recent { // its question is already in Just now: say what it really is instead
			if old.host != r.Host || old.status != stSuspect {
				kept = append(kept, old)
			}
		}
		v.recent = kept
		v.count(t.Company, r.Host, at, false)
		if v.blockingHere() && sideAddress(r.Host) {
			v.block(r.Host)
		} else {
			v.suspects[r.Host] = true // could be the site itself: b blocks it, live doesn't on its own
		}
		v.push(liveEvent{at: at, host: r.Host, name: t.Company.Name, status: stDisguised})
		return
	}
}

// count adds one request to a data collector's row, the graph and the totals.
func (v *liveView) count(company *lookup.CompanySummary, host string, at time.Time, blocked bool) {
	if blocked {
		v.stopped++
	} else {
		v.tracking++
	}
	v.roll(at)
	if back := v.bucketAt - halfSecond(at); back >= 0 && back < liveBuckets {
		v.bucket[(v.bucketAt-back)%liveBuckets]++
	}
	c := v.companies[company.Key()]
	if c == nil {
		c = &liveCompany{key: company.Key(), sum: company, hosts: map[string]int{}}
		v.companies[c.key] = c
	}
	c.count++
	c.last = at
	if blocked {
		c.blocked++
		c.lastBlocked = host
	}
	c.hosts[host]++
}

// block asks for host to be added to the block, once.
func (v *liveView) block(host string) {
	if v.addNote != "" || v.added[host] || v.asking[host] || v.set[host] {
		return
	}
	v.asking[host] = true
	v.pending = append(v.pending, host)
}

// confirm is the blocker saying it added host.
func (v *liveView) confirm(host string) {
	delete(v.asking, host)
	if v.added[host] {
		return
	}
	v.added[host] = true
	v.caught++
	delete(v.suspects, host)
	for i := range v.recent {
		if v.recent[i].host == host && v.recent[i].status != stBlocked {
			v.recent[i].status = stAdded
		}
	}
}

// trackingWords are labels that, in an address no list knows, mean tracking. Only whole labels count, so
// "stats" matches stats.site.com but not statsbomb.com.
var trackingWords = map[string]bool{
	"analytics": true, "telemetry": true, "tracking": true, "tracker": true, "track": true, "trk": true,
	"pixel": true, "beacon": true, "beacons": true, "metrics": true, "smetrics": true, "sstats": true,
	"stats": true, "collect": true, "collector": true, "adserver": true, "adservice": true, "ads": true,
	"adx": true, "tagmanager": true, "sgtm": true,
}

// sideAddress is an address that isn't a site's own front door: not example.com, www.example.com or the like, which
// a site can point at a service that is also a data collector while being the page people open.
func sideAddress(host string) bool { return filter.SideAddress(host) }

func looksLikeTracking(host string) bool {
	labels := strings.Split(host, ".")
	for _, l := range labels[:max(0, len(labels)-2)] { // not the site's own name
		if trackingWords[l] {
			return true
		}
	}
	return false
}

func (v *liveView) push(e liveEvent) {
	v.recent = append([]liveEvent{e}, v.recent...)
	if len(v.recent) > 200 {
		v.recent = v.recent[:200]
	}
}

// roll moves the graph on to now, emptying the half seconds that passed.
func (v *liveView) roll(now time.Time) {
	n := halfSecond(now)
	for i := v.bucketAt + 1; i <= n && i <= v.bucketAt+liveBuckets; i++ {
		v.bucket[i%liveBuckets] = 0
	}
	if n > v.bucketAt {
		v.bucketAt = n
	}
}

// step moves the numbers and bars a little closer to where they belong.
func (v *liveView) step(now time.Time) {
	if v.paused {
		return
	}
	v.roll(now)
	ease := func(from, to float64) float64 {
		if math.Abs(to-from) < 0.05 {
			return to
		}
		return from + (to-from)*0.3
	}
	v.shown = ease(v.shown, float64(v.headline()))
	for _, c := range v.companies {
		c.shown = ease(c.shown, float64(c.count))
	}
}

// key handles one key and says whether to quit.
func (v *liveView) key(k string) bool {
	rank := v.ranking()
	at := -1
	for i, c := range rank {
		if c.key == v.selected {
			at = i
		}
	}
	switch k {
	case "q":
		return true
	case "p", " ":
		v.paused = !v.paused
		if !v.paused {
			held := v.waiting
			v.waiting = nil
			for _, e := range held {
				v.add(e, e.Time)
			}
		}
	case "down", "j":
		if at+1 < len(rank) {
			v.selected = rank[at+1].key
		}
	case "up", "k":
		if at > 0 {
			v.selected = rank[at-1].key
		} else {
			v.selected = ""
		}
	case "esc":
		v.selected = ""
	case "u":
		if h := v.unblockTarget(); h != "" {
			v.unblocks = append(v.unblocks, h)
			if v.allowed == nil {
				v.allowed = filter.Allowed{}
			}
			v.allowed[h] = time.Now().Add(time.Hour).Unix() // at once here; the loop asks the filter
			if v.lastBlocked == h {
				v.lastBlocked = ""
			}
			if c := v.companies[v.selected]; c != nil && c.lastBlocked == h {
				c.lastBlocked = ""
			}
		}
	case "b":
		if v.blockingHere() && v.addNote == "" {
			for h := range v.suspects {
				v.block(h)
			}
			v.suspects = map[string]bool{}
		}
	}
	return false
}

// unblockTarget is what u unblocks: the picked company's address blocked last, or else the last one blocked.
func (v *liveView) unblockTarget() string {
	if !v.blockingHere() || v.addNote == appNote {
		return ""
	}
	if c := v.companies[v.selected]; c != nil {
		return c.lastBlocked
	}
	return v.lastBlocked
}

// headline is the big number: with blocking on here, what was blocked; otherwise the tracking requests.
func (v *liveView) headline() int {
	if v.blockingHere() {
		return v.stopped // a request that got through and was then blocked counts once, as got through
	}
	return v.tracking
}

func (v *liveView) ranking() []*liveCompany {
	out := make([]*liveCompany, 0, len(v.companies))
	for _, c := range v.companies {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].count != out[j].count {
			return out[i].count > out[j].count
		}
		return out[i].sum.Name < out[j].sum.Name
	})
	return out
}

// ---------------------------------------------------------------------------------------------------------------
// Drawing

func (v *liveView) paint(code, s string) string {
	if !v.color || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}
func (v *liveView) bold(s string) string { return v.paint("1", s) }
func (v *liveView) dim(s string) string  { return v.paint("2", s) }
func (v *liveView) blue(s string) string {
	if v.panel {
		return v.paint((&canvas{full: fullColour()}).code(inkGreen, false), s)
	}
	return v.paint("38;5;33", s)
}

// dress puts the screen's lines on the menu's colours, w wide.
func (v *liveView) dress(lines []string, w int) []string {
	if !v.panel {
		return lines
	}
	c := canvas{full: fullColour()}
	base := "\x1b[0;" + c.code(mix(night, dusk, .5), true) + ";" + c.code(inkWhite, false) + "m"
	soft := "\x1b[" + c.code(inkSoft, false) + "m"
	out := make([]string, len(lines))
	for i, l := range lines {
		l += strings.Repeat(" ", max(0, w-visibleLen(l)))
		l = strings.ReplaceAll(strings.ReplaceAll(l, "\x1b[0m", base), "\x1b[2m", soft)
		out[i] = base + l
		if v.art {
			out[i] = pinned(out[i])
		}
	}
	return out
}

// pinned says where the next letter goes after each drawing, however wide the terminal takes those for.
func pinned(l string) string {
	var b strings.Builder
	col, esc, drawn := 0, false, false
	for _, r := range l {
		if r == '\x1b' {
			esc = true
		} else if esc {
			esc = r != 'm'
		} else {
			if is := r >= 0x10A000; drawn && !is {
				fmt.Fprintf(&b, "\x1b[%dG", col+1)
				drawn = false
			} else {
				drawn = is
			}
			col++
		}
		b.WriteRune(r)
	}
	return b.String()
}

// fit makes s exactly n characters wide.
func fit(s string, n int) string {
	if n <= 0 {
		return ""
	}
	s = truncate(s, n)
	return s + strings.Repeat(" ", n-visibleLen(s))
}

// ends puts l at the left and r at the right of a line n wide.
func ends(l, r string, n int) string {
	return l + strings.Repeat(" ", max(1, n-visibleLen(l)-visibleLen(r))) + r
}

var bigDigits = map[rune][3]string{
	'0': {"█▀█", "█ █", "▀▀▀"}, '1': {"▀█ ", " █ ", "▀▀▀"}, '2': {"▀▀█", "█▀▀", "▀▀▀"}, '3': {"▀▀█", " ▀█", "▀▀▀"},
	'4': {"█ █", "▀▀█", "  ▀"}, '5': {"█▀▀", "▀▀█", "▀▀▀"}, '6': {"█▀▀", "█▀█", "▀▀▀"}, '7': {"▀▀█", "  █", "  ▀"},
	'8': {"█▀█", "█▀█", "▀▀▀"}, '9': {"█▀█", "▀▀█", "▀▀▀"},
}

func big(n int) [3]string {
	var out [3]string
	for i, d := range fmt.Sprint(n) {
		for row := range out {
			if i > 0 {
				out[row] += " "
			}
			out[row] += bigDigits[d][row]
		}
	}
	return out
}

func (v *liveView) clock(now time.Time) string {
	s := int(now.Sub(v.began).Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// frame draws the screen: at most h lines, none wider than w.
func (v *liveView) frame(w, h int, now time.Time) []string {
	if w < 56 || h < 16 {
		return []string{"", " Make this window a little bigger."}
	}
	inner := min(w, liveMaxWidth) - 4
	var out []string
	line := func(s string) { out = append(out, strings.TrimRight("  "+s, " ")) }

	state := v.blue("●") + " Live"
	if v.paused {
		state = v.dim("‖ Paused")
	}
	if v.blockingHere() {
		state += v.dim("  ·  ") + v.paint("32", "Blocking on")
	}
	line("")
	right, short := v.label+"  "+v.clock(now), v.clock(now)
	if v.resumed {
		short = "Today, since " + v.began.Local().Format("3:04 PM")
		right = v.label + "  " + short
	}
	if visibleLen("Privatize  "+state)+len([]rune(right))+2 > inner {
		right = short // a narrow window: the clock only
	}
	line(ends(v.bold("Privatize")+"  "+state, v.dim(right), inner))
	line("")

	num := big(int(math.Round(v.shown)))
	if v.art {
		num = [3]string{}
		for _, r := range comma(int(math.Round(v.shown))) {
			for row, part := range artTable[string(r)] {
				num[row] += part
			}
		}
	}
	share := "nothing looked up yet"
	if v.lookups > 0 {
		share = fmt.Sprintf("%d%% of %s", int(math.Round(100*float64(v.tracking+v.stopped)/float64(v.lookups))), n(v.lookups, "lookup", "lookups"))
	}
	today := ""
	if v.resumed {
		today = " today"
	}
	word, second := "tracking requests", "to "+n(len(v.companies), "data collector", "data collectors")
	if v.headline() == 1 {
		word = "tracking request"
	}
	if v.blockingHere() {
		word += " blocked"
		second = "from " + n(len(v.companies), "data collector", "data collectors")
		switch {
		case v.tracking == 0:
			second += v.dim("  ·  nothing got through")
		case v.caught > 0:
			second += v.dim("  ·  ") + v.paint("33", fmt.Sprintf("%d got through", v.tracking)) + v.dim(", "+n(v.caught, "address", "addresses")+" blocked since")
		default:
			second += v.dim("  ·  ") + v.paint("33", fmt.Sprintf("%d got through", v.tracking))
		}
		share = "Live can't see every block, so the real number is higher"
		if v.resumed {
			share = comma(v.before.Blocked+v.stopped) + " in all, since " + time.Unix(v.before.Since, 0).Local().Format("2 January")
		}
	}
	word += today
	room := inner - visibleLen(num[0]) - 3 // the big number is wider with more digits
	line(v.blue(num[0]) + "   " + v.bold(truncate(word, room)))
	line(v.blue(num[1]) + "   " + truncate(second, room))
	line(v.blue(num[2]) + "   " + v.dim(truncate(share, room)))
	line("")
	if h >= 22 {
		top, bottom := v.graph(inner)
		line(v.blue(top))
		line(v.blue(bottom))
		line(ends(v.dim(fmt.Sprintf("%d seconds ago", inner/2)), v.dim("now"), inner))
		line("")
	}

	body := h - len(out) - 2 // a gap and the footer
	if len(v.companies) == 0 && v.scam == 0 {
		idle := []string{v.idle}
		if v.blockingHere() {
			idle = []string{
				"Blocking is on: " + n(v.blocked, "address is", "addresses are") + " stopped on " + thisComputerInText() + ".",
				"Blocked requests show up here when live can see them.",
				"Any data collector that still gets through is blocked right away.",
			}
		}
		for _, s := range idle {
			line(v.dim(truncate(s, inner)))
		}
	} else if inner+4 >= liveWide {
		left := inner/2 - 2
		l, r := v.rankLines(left, body, now), v.sideLines(inner-left-4, body, now)
		for i := 0; i < body && (i < len(l) || i < len(r)); i++ {
			a, b := "", ""
			if i < len(l) {
				a = l[i]
			}
			if i < len(r) {
				b = r[i]
			}
			line(a + strings.Repeat(" ", max(0, left-visibleLen(a))) + "    " + b)
		}
	} else {
		lower := min(max(4, body*2/5), 9)
		if body < 10 && v.selected == "" {
			lower = -1 // too short for both: the ranking matters more
		}
		for _, s := range v.rankLines(inner, body-lower-1, now) {
			line(s)
		}
		if lower > 0 {
			line("")
			for _, s := range v.sideLines(inner, lower, now) {
				line(s)
			}
		}
	}
	for len(out) < h-1 {
		out = append(out, "")
	}
	out = out[:h-1]
	keys, note := "q quit   p pause   ↑↓ look closer", "Watching only. To block them: privatize block on"
	if v.blockingHere() {
		note = "New ones are blocked as they show up"
		if v.addNote != "" {
			note = v.addNote
		}
	}
	if v.selected != "" {
		keys = "q quit   p pause   ↑↓ look closer   esc back"
	}
	if v.blockingHere() && len(v.suspects) > 0 && v.addNote == "" { // only when b can block them
		keys += fmt.Sprintf("   b block maybe (%d)", len(v.suspects))
	}
	if v.unblockTarget() != "" {
		keys += "   u unblock"
	}
	if v.flash != "" && now.Before(v.flashUntil) {
		note = v.flash
	}
	if len([]rune(keys+note))+3 > inner {
		switch v.addNote {
		case "":
			note = "Nothing sent"
		case appNote:
			note = "The app blocks them"
		default:
			note = "Can't block new ones"
		}
	}
	if len([]rune(keys+note))+3 > inner {
		keys = "q quit   p pause"
	}
	if len([]rune(keys+note))+3 > inner {
		note = ""
	}
	line(v.dim(ends(keys, note, inner)))
	return out
}

// graph shows tracking requests, one column per half second and two rows high, newest at the right.
func (v *liveView) graph(width int) (top, bottom string) {
	at := func(back int) float64 {
		if back < 0 || back >= liveBuckets {
			return 0
		}
		return float64(v.bucket[(v.bucketAt-int64(back))%liveBuckets])
	}
	peak := 3.0
	cols := make([]float64, width)
	for i := range cols {
		back := width - 1 - i
		cols[i] = at(back) + (at(back-1)+at(back+1))/4 // softened a little by its neighbours
		peak = max(peak, cols[i])
	}
	blocks := []rune(" ▁▂▃▄▅▆▇█")
	var t, b strings.Builder
	if v.art {
		for _, c := range cols {
			level := int(math.Round(c / peak * 16))
			hi, lo := strconv.Itoa(max(level-8, 0)), strconv.Itoa(min(level, 8))
			b.WriteString(artTable["f"+lo+lo][0])
			if hi == "0" {
				t.WriteString(" ")
			} else {
				t.WriteString(artTable["b"+hi+hi][0])
			}
		}
		return t.String(), b.String()
	}
	for _, c := range cols {
		level := int(math.Round(c / peak * 16))
		b.WriteRune(blocks[min(max(level, 1), 8)])
		t.WriteRune(blocks[max(level-8, 0)])
	}
	return t.String(), b.String()
}

// bar is a thin line, to half a character: solid blocks would run into the row above.
func bar(length float64) string {
	halves := max(1, int(math.Round(length*2)))
	return strings.Repeat("━", halves/2) + strings.Repeat("╸", halves%2)
}

func (v *liveView) rankLines(width, rows int, now time.Time) []string {
	out := []string{ends(v.dim("Data collectors"), v.dim("Requests"), width)}
	rank := v.ranking()
	room := rows - 1
	if len(rank) == 0 || room < 1 {
		return out
	}
	// Scroll just enough to keep the chosen company in sight.
	first := 0
	for i, c := range rank {
		if c.key == v.selected && i >= room {
			first = i - room + 1
		}
	}
	nameW, roleW := 18, 0
	if width >= 58 {
		nameW, roleW = 20, 16
	}
	barW := width - 2 - nameW - roleW - 7
	peak := 1.0
	for _, c := range rank {
		peak = max(peak, c.shown)
	}
	for i := first; i < len(rank) && i < first+room; i++ {
		c := rank[i]
		if i == first+room-1 && i < len(rank)-1 && v.selected == "" {
			out = append(out, v.dim(fmt.Sprintf("  and %d more", len(rank)-i)))
			break
		}
		name, mark := fit(c.sum.Name, nameW-1)+" ", "  "
		if now.Sub(c.last) < 900*time.Millisecond {
			mark = v.blue("• ")
			name = v.bold(name)
		}
		if c.key == v.selected {
			mark = v.blue("› ")
			name = v.bold(name)
		}
		b := bar(c.shown / peak * float64(barW))
		out = append(out, mark+name+v.dim(fit(c.sum.RoleLabel, roleW-min(1, roleW))+strings.Repeat(" ", min(1, roleW)))+
			v.blue(b)+strings.Repeat(" ", max(0, barW-len([]rune(b))))+fmt.Sprintf("%7s", comma(c.count)))
	}
	return out
}

func (v *liveView) sideLines(width, rows int, now time.Time) []string {
	if c := v.companies[v.selected]; c != nil {
		return v.companyLines(c, width, rows)
	}
	out := []string{v.dim("Just now")}
	nameW, tagW := 8, 0
	for i, e := range v.recent {
		if i < rows {
			nameW = max(nameW, len([]rune(e.name))+1)
			tagW = max(tagW, visibleLen(v.tag(e.status)))
		}
	}
	nameW = min(nameW, 20, width*2/5)
	clock := tagW == 0 || width >= 70 // with the words at the end, a narrow column has no room for the time
	for _, e := range v.recent {
		if len(out) >= rows {
			break
		}
		tag := v.tag(e.status)
		room := width - nameW - min(tagW+1, tagW)
		if clock {
			room -= 10
		}
		name, host := fit(e.name, nameW-1)+" ", truncate(e.host, max(8, room))
		if e.scam {
			name = v.paint("1;31", name)
		} else if e.status == stSuspect {
			name, host = v.dim(name), v.dim(host)
		} else if now.Sub(e.at) < 900*time.Millisecond {
			name = v.bold(name)
		} else {
			host = v.dim(host)
		}
		left := name + host
		if clock {
			left = v.dim(e.at.Local().Format("15:04:05")) + "  " + left
		}
		if tagW > 0 {
			left = ends(left, tag, width)
		}
		out = append(out, left)
	}
	return out
}

// tag is the word at the end of a line in Just now.
func (v *liveView) tag(status string) string {
	switch status {
	case stBlocked:
		return v.paint("32", "blocked")
	case stThrough:
		return v.paint("33", "got through")
	case stAdded:
		return v.paint("32", "blocked now")
	case stDisguised:
		return v.paint("33", "in disguise")
	case stSuspect:
		return v.dim("maybe tracking")
	case stAllowed:
		return v.dim("unblocked")
	}
	return ""
}

// companyLines is the closer look at one company.
func (v *liveView) companyLines(c *liveCompany, width, rows int) []string {
	var out []string
	add := func(s string) {
		if len(out) < rows {
			out = append(out, s)
		}
	}
	about := c.sum.RoleLabel
	if c.sum.Parent != nil && *c.sum.Parent != "" && *c.sum.Parent != c.sum.Name {
		about += ", part of " + *c.sum.Parent
	}
	name := truncate(c.sum.Name, width/2)
	add(v.bold(name) + "  " + v.dim(truncate(about, width-visibleLen(name)-2)))
	ro := v.ix.Roles[c.sum.Role]
	if room := rows - 2 - min(len(c.hosts), 4) - 2; len(ro.Collects) > 0 && room > 1 {
		add("")
		add(v.dim("Companies like this usually collect"))
		for _, item := range ro.Collects[:min(len(ro.Collects), room-1)] {
			add(truncate(item, width))
		}
		add("")
		add(ends(v.dim("Addresses asked for"), v.dim("Requests"), width))
	}
	hosts := make([]string, 0, len(c.hosts))
	for h := range c.hosts {
		hosts = append(hosts, h)
	}
	sort.Slice(hosts, func(i, j int) bool {
		if c.hosts[hosts[i]] != c.hosts[hosts[j]] {
			return c.hosts[hosts[i]] > c.hosts[hosts[j]]
		}
		return hosts[i] < hosts[j]
	})
	for _, h := range hosts {
		add(ends(truncate(h, width-8), comma(c.hosts[h]), width))
	}
	return out
}

func comma(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// goodbye is the line left in the terminal afterwards.
func (v *liveView) goodbye(now time.Time) string {
	if v.resumed {
		s := fmt.Sprintf("Today so far: %s to %s.", n(v.tracking, "tracking request", "tracking requests"), n(len(v.companies), "data collector", "data collectors"))
		if v.blockingHere() {
			s = fmt.Sprintf("Today so far: %s blocked, from %s, and %d got through.", n(v.stopped, "tracking request", "tracking requests"), n(len(v.companies), "data collector", "data collectors"), v.tracking)
		}
		return s + "\n" + v.dim("Still counting in the background. Nothing is sent anywhere.")
	}
	s := fmt.Sprintf("Watched for %s: %s to %s.", v.clock(now), n(v.tracking, "tracking request", "tracking requests"), n(len(v.companies), "data collector", "data collectors"))
	if v.blockingHere() {
		s = fmt.Sprintf("Watched for %s with blocking on: %s blocked, from %s, and %d got through.", v.clock(now),
			n(v.stopped, "tracking request", "tracking requests"), n(len(v.companies), "data collector", "data collectors"), v.tracking)
		if v.caught > 0 {
			s += fmt.Sprintf("\nLive blocked %s that got through. Undo with: privatize block off", n(v.caught, "address", "addresses"))
		}
	}
	var names []string
	for i, c := range v.ranking() {
		if i < 3 {
			names = append(names, c.sum.Name)
		}
	}
	if len(names) > 0 {
		s += "\nBusiest: " + strings.Join(names, ", ") + "."
	}
	if v.caught > 0 {
		return s + "\n" + v.dim("Nothing was sent anywhere.")
	}
	return s + "\n" + v.dim("Nothing was saved or sent.")
}
