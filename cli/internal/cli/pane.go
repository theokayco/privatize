package cli

import (
	"bytes"
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/api"
	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/lookup"
	"github.com/theokayco/privatize/cli/internal/report"
)

// The right side of the menu: two boxes that change with the chosen item. They hold this computer's own numbers, or the
// place to type and the answer, so nothing leaves the screen that doesn't have to.

type tone int

const (
	plainRow tone = iota
	goodRow
	badRow
	quietRow
	headRow
)

type sideRow struct {
	left, right string
	share       float64 // a line this long, of the room there is
	tone        tone
	pick        string // what choosing it means; "" can't be chosen
}

type side struct {
	title string
	big   string
	tiles [][2]string
	say   []string
	field bool
	ghost string // what the empty field says
	hint  string
	key   string // the key the hint is about

	low  string
	rows []sideRow
	bars []int64
}

// pane is what someone is doing on the right side.
type pane struct {
	open  bool
	key   string
	typed string
	sel   int // the chosen row among those that can be, -1 for none
	top   int
	site  string // allow: the site picked, before for how long
	busy  bool
	rows  []sideRow // an answer
	about string    // help: the command it's about
}

func (p *pane) picks(rows []sideRow) (at []int) {
	for i, r := range rows {
		if r.pick != "" {
			at = append(at, i)
		}
	}
	return at
}

func say(width int, tone tone, text ...string) (rows []sideRow) {
	for _, t := range text {
		in := len(t) - len(strings.TrimLeft(t, " "))
		in = min(in, width/2)
		for _, l := range wrap(t, width-in) {
			rows = append(rows, sideRow{left: strings.Repeat(" ", in) + l, tone: tone})
		}
		if strings.TrimSpace(t) == "" {
			rows = append(rows, sideRow{})
		}
	}
	return rows
}

// ranked are companies with their numbers and a line as long as each one's share.
func ranked(list []companyTotal, blocked, pick bool) (rows []sideRow) {
	for i, c := range list {
		if i == 40 {
			break
		}
		r := sideRow{left: c.Name, right: report.Number(c.count(blocked)), share: float64(c.count(blocked)) / float64(list[0].count(blocked))}
		if pick {
			r.pick = c.Name
		}
		rows = append(rows, r)
	}
	return rows
}

// today is what v counted today, as totals.
func (v *liveView) today() totals { return totals{}.plus(v) }

func (v *liveView) inAll() totals { return v.before.plus(v) }

func (f *screenFacts) numbers(s *side, all bool) {
	v := f.feed
	if v == nil && f.stats != nil { // the counts, for people who can't read the filter's names
		s.title, s.big = "Blocked today", report.Number(int(f.stats.Blocked))
		s.tiles = [][2]string{{report.Number(int(f.stats.Lookups)), "Lookups today"}, {report.Number(f.stats.Rules), "On the list"}}
		return
	}
	if v == nil {
		s.title = "Your totals"
		s.say = []string{"Nothing is counting on " + thisComputerInText() + " yet.", "Start it once, and your numbers keep going even while privatize is closed."}
		if f.hint != "" {
			s.hint, s.key = f.hint, "w"
		} else {
			s.say[1] = "Open live to watch for as long as it's open."
		}
		return
	}
	d, a := v.today(), v.inAll()
	word, n, m := "Blocked", d.Blocked, a.Blocked
	if !v.blockingHere() {
		word, n, m = "Tracking requests", d.Through, a.Through
	}
	if all {
		s.title, s.big = word+" in all", report.Number(m)
		s.tiles = [][2]string{{report.Number(n), "Today"}, {report.Number(a.Lookups), "Lookups"}, {time.Unix(a.Since, 0).Local().Format("2 Jan"), "Since"}}
	} else {
		s.title, s.big = word+" today", report.Number(n)
		s.tiles = [][2]string{{report.Number(m), "In all"}, {report.Number(d.Lookups), "Lookups today"}, {report.Number(len(d.Companies)), "Companies"}}
	}
}

// known is what's ready, while there are no numbers.
func (s *side) known() {
	m := data.Current()
	s.low = "Ready to count"
	s.rows = []sideRow{{left: "Data collector addresses", right: report.Number(m.ListSizes["data-collectors"])}, {left: "Companies behind them", right: report.Number(m.Companies)},
		{left: "Scam sites", right: report.Number(m.ListSizes["scam"])}}
	if t, err := time.Parse("2006-01-02", m.ListVersion); err == nil {
		s.rows = append(s.rows, sideRow{left: "List updated", right: t.Format("2 Jan")})
	}
}

// side is what the right side shows for an item. width is the room for text in it.
func (a *App) side(key string, st homeState, f screenFacts, width int) side {
	var s side
	p, v := f.pane, f.feed
	if !p.open || p.key != key {
		p = pane{sel: -1}
	}
	blocks := v != nil && v.blockingHere()
	top := func(all bool) {
		t := v.today()
		s.low = "Top blocked today"
		if all {
			t, s.low = v.inAll(), "Top blocked in all"
		}
		if !blocks {
			s.low = strings.Replace(s.low, "Top blocked", "Top data collectors", 1)
		}
		if s.rows = ranked(t.top(), t.Blocked > 0, false); len(s.rows) == 0 {
			s.rows = say(width, quietRow, "Nothing yet. Open an app or a website, and it shows here.")
		}
	}
	switch key {
	case "live":
		if f.numbers(&s, false); v != nil {
			s.hint = "Counting since " + time.Unix(v.before.Since, 0).Local().Format("2 January")
			top(false)
		} else if s.known(); f.stats != nil {
			s.low = "On the list"
		}
	case "app":
		if f.numbers(&s, true); v == nil {
			s.known()
			break
		}
		s.hint = "Enter opens the Privatize app."
		s.low, s.bars = "Today, hour by hour", v.hours
	case "block":
		if !st.blocking {
			s.title = "Turn blocking on"
			s.say = []string{"Blocks data collectors for every app and browser on " + thisComputerInText() + ".", "It asks for your password. Turn it off here any time, and everything goes back."}
			if v != nil && len(v.inAll().Companies) > 0 {
				s.low, s.rows = "It would stop", ranked(v.inAll().top(), v.inAll().Blocked > 0, false)
			} else if s.known(); true {
				s.low = "It blocks"
			}
			break
		}
		s.title = "Turn blocking off"
		s.say = []string{"Everything goes back to how it was, and data collectors get your requests again.", "It asks for your password. To open one site, use Unblock a site instead."}
		s.low = "Just blocked"
		if v != nil {
			s.rows = v.lately(false, 40)
		}
		if len(s.rows) == 0 {
			s.rows = say(width, quietRow, "Nothing since you opened this.")
		}
	case "allow":
		s.title, s.field, s.ghost, s.hint = "Unblock a site", true, "Type a site, like example.com", "Or pick one below with ↑ ↓"
		s.low = "Blocked lately"
		if v != nil {
			s.rows = v.lately(true, 40)
		}
		if len(s.rows) == 0 {
			s.rows = say(width, quietRow, "Nothing blocked yet. Sites that were blocked show here.")
		}
		if p.site != "" {
			s.title, s.field, s.say, s.hint = "Unblock "+p.site, false, []string{"For how long?"}, ""
			s.low, s.rows = "Pick one", []sideRow{{left: "For 1 hour", pick: "hour"}, {left: "For good", pick: "good"}}
		}
	case "check":
		if st.key == "" {
			s.title = "Check a link"
			s.say = []string{"Checks a link against scam, phishing and malware lists.", "It comes with Pro. The app's Pro works here too."}
			s.low, s.rows = "To use it", signInRows()
			break
		}
		s.title, s.field, s.ghost, s.hint = "Check a link", true, "Paste a link, and press Enter", "We can't see what you check."
		s.low = "How it works"
		s.rows = say(width, quietRow, "The link is scrambled on "+thisComputerInText()+", and only 5 characters of that are sent.", "The comparison with the scam lists happens here.")
		if p.busy {
			s.low, s.rows = "Checking", say(width, quietRow, "One moment…")
		} else if p.rows != nil {
			s.low = "The answer"
		}
	case "who":
		s.title, s.field, s.ghost, s.hint = "Who is this?", true, "Type an address or a company", "Looked up here. Nothing is sent."
		if q := strings.TrimSpace(p.typed); q != "" {
			s.low, s.rows = f.answer(q, width)
		} else if v != nil && len(v.inAll().Companies) > 0 {
			s.low, s.rows = "Seen most on "+thisComputerInText(), ranked(v.inAll().top(), v.inAll().Blocked > 0, true)
		} else {
			s.low = "For example"
			for _, k := range onTheList {
				s.rows = append(s.rows, sideRow{left: k[0], right: k[1], pick: k[0]})
			}
		}
	case "plan":
		if st.key == "" {
			s.title = "Sign in"
			s.say = []string{"Pro checks links and adds the scam list to what's blocked.", "Everything free works without signing in."}
			s.low, s.rows = "How", signInRows()
			break
		}
		s.title, s.say = "Your plan", []string{"Free. You're signed in on " + thisComputerInText() + ".", "Get Pro with: " + Typed() + " upgrade"}
		if st.pro {
			s.say = []string{"Pro. Link checks and the scam list are on.", "Signed in on " + thisComputerInText() + "."}
		}
		s.low, s.rows = "Choose", []sideRow{{left: "Back", pick: "back"}, {left: "Sign out of " + thisComputerInText(), pick: "out"}}
	case "help":
		s.title = "All commands"
		s.say = []string{"Everything here is also a command, with more options.", "Type " + Typed() + " and its name in the terminal."}
		s.low = "Commands"
		for _, c := range commands {
			s.rows = append(s.rows, sideRow{left: fit(c.name, 13) + c.summary, pick: c.name})
		}
		if p.about != "" {
			s.title, s.low = "privatize "+p.about, "How to use it"
			s.say = nil
			for _, c := range commands {
				if c.name == p.about {
					s.say = []string{c.summary + "."}
				}
			}
		} else if at := p.picks(s.rows); p.sel >= 0 && p.sel < len(at) {
			c := commands[at[p.sel]]
			s.title, s.say, s.hint = "privatize "+c.name, []string{c.summary + "."}, "Enter shows how to use it"
		}
	case "quit":
		f.numbers(&s, true)
		s.hint = ""
		s.low = "After you quit"
		s.rows = say(width, plainRow, f.after(st)...)
		s.rows = append(s.rows, say(width, quietRow, "To come back, type: "+Typed())...)
	case "link":
		s.title = "Use Pro from the app"
		s.say = []string{"Have Privatize Pro on your phone? It works here too.", "Enter shows a code to scan with the phone. No account needed."}
		s.steps("Press Enter", "Scan the code with your phone", "Approve it in the Privatize app")
	case "email":
		s.title = "Sign in with email"
		s.say = []string{"Opens your browser. You get a link by email, and no password.", ""}
		s.steps("Press Enter", "Type your email in the browser", "Open the link we send you")
	case "back":
		f.numbers(&s, false)
		if v != nil {
			top(false)
		} else {
			s.known()
		}
	}
	if p.rows != nil {
		s.rows = p.rows
	}
	return s
}

func (s *side) steps(list ...string) {
	s.low = "How it goes"
	for i, l := range list {
		s.rows = append(s.rows, sideRow{left: strconv.Itoa(i+1) + "  " + l})
	}
}

func signInRows() []sideRow {
	return []sideRow{{left: "Use Pro from the app", right: "with your phone", pick: "link"}, {left: "Sign in with email", right: "in your browser", pick: "email"}}
}

// after says what goes on when the menu is closed.
func (f *screenFacts) after(st homeState) []string {
	blocking := "Blocking is off."
	switch {
	case st.app:
		blocking = "The Privatize app keeps blocking."
	case st.blocking:
		blocking = "Blocking stays on for every app and browser."
	}
	counting := "Nothing keeps counting."
	if f.feed != nil || f.stats != nil {
		counting = "Your numbers keep counting."
	}
	return []string{blocking, counting}
}

// lately is what was blocked, newest first and each address once.
func (v *liveView) lately(pick bool, most int) (rows []sideRow) {
	seen := map[string]bool{}
	for _, e := range v.recent {
		if e.status != stBlocked || seen[e.host] || strings.HasSuffix(e.host, filter.CheckSuffix) || len(rows) == most {
			continue
		}
		seen[e.host] = true
		r := sideRow{left: e.host, right: e.at.Local().Format("15:04:05")}
		if pick {
			r.pick = e.host
		}
		rows = append(rows, r)
	}
	return rows
}

// answer says who q is, from the lists on this computer.
func (f *screenFacts) answer(q string, width int) (title string, rows []sideRow) {
	ix, _, err := data.Index()
	if err != nil {
		return "No answer", say(width, badRow, "The company map couldn't be read.")
	}
	company := func(c *lookup.Company) {
		pr := ix.Profile(c)
		sum := ix.Summary(c)
		line := sum.RoleLabel
		if r := sum.RiskText(); r != "" {
			line += " · " + r + " risk"
		}
		rows = append(rows, sideRow{left: c.Name, right: line, tone: headRow})
		if c.Parent != nil && *c.Parent != "" && *c.Parent != c.Name {
			rows = append(rows, sideRow{left: "Part of " + *c.Parent})
		}
		if f.feed != nil {
			key := sum.Key()
			d, all := f.feed.today().Companies[key], f.feed.inAll().Companies[key]
			if all != nil {
				if d == nil {
					d = &companyTotal{}
				}
				word, x, y := "Blocked here", d.Blocked, all.Blocked
				if y == 0 {
					word, x, y = "Tracking requests here", d.Through, all.Through
				}
				rows = append(rows, sideRow{left: word, right: report.Number(x) + " today, " + report.Number(y) + " in all", tone: goodRow})
			}
		}
		rows = append(rows, say(width, plainRow, pr.Does)...)
		if len(c.Domains) > 0 {
			rows = append(rows, say(width, quietRow, "Addresses: "+strings.Join(c.Domains, ", "))...)
		}
	}
	if h, ok := lookup.NormalizeHost(q); ok && strings.Contains(h, ".") {
		r := ix.Resolve(q)
		if r.Error != "" {
			return "Keep typing", say(width, quietRow, "An address looks like example.com.")
		}
		switch {
		case r.Kind == "scam":
			return "On a scam list", append(say(width, badRow, r.Host+" is on a scam list. Don't open it."), say(width, plainRow, "Privatize blocks it with Pro.")...)
		case r.Kind == "protected":
			return "Not a data collector", say(width, plainRow, "People rely on it, for signing in or for the system itself, so privatize never blocks it.")
		case r.DataCollector && r.Company != nil && r.Company.ID != nil && ix.Company(*r.Company.ID) != nil:
			company(ix.Company(*r.Company.ID))
			return "A data collector", rows
		case r.DataCollector:
			name := "Its company isn't in our map."
			if r.Company != nil {
				name = r.Company.Name
			}
			return "A data collector", append(say(width, headRow, name), say(width, quietRow, "It's on the list of addresses that collect data.")...)
		}
		if under := addressesUnder(ix, r.Host); len(under) > 0 {
			rows = say(width, plainRow, "The site itself isn't on the list, but these addresses under it are:")
			for _, u := range under {
				rows = append(rows, sideRow{left: u[0], right: u[1], tone: headRow})
			}
			return "Parts of it collect data", rows
		}
		return "Not on our lists", say(width, plainRow, "We don't know "+r.Host+" as a data collector.", "That isn't proof that it doesn't collect anything.")
	}
	c := findCompany(ix, q)
	like := similarCompanies(ix, q)
	if c == nil && len(like) == 1 {
		c = like[0]
	}
	if c != nil {
		company(c)
		return "The company", rows
	}
	for _, l := range like {
		rows = append(rows, sideRow{left: l.Name, right: ix.Summary(l).RoleLabel, pick: l.Name})
	}
	if len(rows) == 0 && len(q) > 1 { // while it's being typed
		for _, l := range ix.Companies() {
			if strings.HasPrefix(strings.ToLower(l.Name), strings.ToLower(q)) {
				rows = append(rows, sideRow{left: l.Name, right: ix.Summary(l).RoleLabel, pick: l.Name})
			}
		}
		if c := closestCompany(ix, q); c != nil && len(rows) == 0 {
			rows = append(rows, sideRow{left: c.Name, right: ix.Summary(c).RoleLabel, pick: c.Name})
		}
	}
	if len(rows) > 0 {
		return "It could be", rows
	}
	return "Keep typing", say(width, quietRow, "No company on our map by that name yet.")
}

// addressesUnder are listed addresses that belong to a site that isn't listed itself: graph.facebook.com for facebook.com.
func addressesUnder(ix *lookup.Index, host string) (out [][2]string) {
	host = strings.TrimPrefix(host, "www.")
	for _, c := range ix.Companies() {
		for _, d := range c.Domains {
			if strings.HasSuffix(d, "."+host) && ix.Resolve(d).DataCollector {
				out = append(out, [2]string{d, c.Name})
			}
		}
	}
	slices.SortFunc(out, func(a, b [2]string) int { return strings.Compare(a[0], b[0]) })
	return out
}

// checkLink answers about one link, privately.
func (a *App) checkLink(ctx context.Context, link string, width int) []sideRow {
	c, source := a.client()
	if source == "" {
		return say(width, badRow, "Sign in first.")
	}
	r, err := c.CheckRange(ctx, link, api.NewRangeCache())
	var p *api.Problem
	switch {
	case errors.As(err, &p) && (p.Status == 401 || p.Status == 402 || p.Status == 403):
		return append(say(width, badRow, "Link checks come with Pro."), say(width, plainRow, "Use Pro from the app, or run: privatize upgrade")...)
	case errors.As(err, &p) && p.Status == 429:
		return say(width, badRow, "That's many checks in a short time. Try again in a minute.")
	case err != nil:
		return append(say(width, badRow, "Couldn't check it."), say(width, plainRow, "Is this computer online? "+upperFirst(err.Error()))...)
	case r.Verdict == "listed":
		return append(say(width, badRow, "This link is on a scam list. Don't open it."), say(width, plainRow, r.Host)...)
	case r.Verdict == "invalid":
		return say(width, badRow, "That isn't a link we can read. It looks like example.com/page.")
	}
	return append(say(width, goodRow, "Not on any scam list."), say(width, plainRow, r.Host, "A new scam may not be listed yet, so still take care.")...)
}

// captured is what a command prints.
func (a *App) captured(args ...string) string {
	var b bytes.Buffer
	c := &App{Out: &b, Err: &b, In: strings.NewReader(""), Now: a.Now, HostsFile: a.HostsFile, ctx: a.ctx, Width: 78}
	c.Run(args)
	return b.String()
}

// paneKey is a key for the right side. choice isn't "" when the screen has to be left for it.
func (a *App) paneKey(k string, st homeState, f *screenFacts, s side, width int, done chan<- []sideRow) (choice string) {
	p := &f.pane
	at := p.picks(s.rows)
	pick := ""
	if p.sel >= 0 && p.sel < len(at) {
		pick = s.rows[at[p.sel]].pick
	}
	fresh := func() { p.rows, p.sel, p.top, p.busy = nil, -1, 0, false }
	switch k {
	case "ctrl-c", "ctrl-d", "eof":
		return "quit"
	case "esc":
		switch {
		case p.site != "":
			p.site = ""
			fresh()
		case p.about != "":
			p.about = ""
			fresh()
			p.sel = 0
		case p.typed != "":
			p.typed = ""
			fresh()
		default:
			*p = pane{}
		}
	case "up", "down":
		if len(at) == 0 {
			if k == "up" {
				p.top = max(0, p.top-1)
			} else {
				p.top = min(p.top+1, max(0, len(s.rows)-1))
			}
			return ""
		}
		if k == "up" {
			p.sel = max(p.sel-1, map[bool]int{true: -1}[s.field])
		} else {
			p.sel = min(p.sel+1, len(at)-1)
		}
	case "enter":
		switch {
		case p.key == "allow" && p.site != "" && pick != "":
			return a.unblock(p, pick, width)
		case p.key == "allow":
			site := filter.CleanName(p.typed)
			if pick != "" {
				site = pick
			}
			if site == "" {
				if strings.TrimSpace(p.typed) != "" {
					p.rows = say(width, badRow, "That isn't a site's address. It looks like example.com.")
				}
				return ""
			}
			fresh()
			p.site, p.sel = site, 0
		case p.key == "who" && pick != "":
			fresh()
			p.typed = pick
		case p.key == "check" && s.field:
			link := strings.TrimSpace(p.typed)
			if link == "" || p.busy {
				return ""
			}
			fresh()
			p.busy = true
			ctx := a.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			go func() {
				ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
				defer cancel()
				done <- a.checkLink(ctx, link, width)
			}()
		case p.key == "help" && p.about == "" && pick != "":
			p.about = pick
			var lines []string
			for _, l := range strings.Split(strings.TrimSpace(a.captured(pick, "--help")), "\n") {
				lines = append(lines, strings.ReplaceAll(l, "\t", "  "))
			}
			fresh()
			p.rows = say(width, plainRow, lines...)
		case pick == "back":
			*p = pane{}
		case pick != "" && p.key != "help":
			return pick
		}
	case "\x7f", "\b", "\x15":
		if r := []rune(p.typed); s.field && len(r) > 0 {
			p.typed = string(r[:len(r)-1])
			if k == "\x15" {
				p.typed = ""
			}
			fresh()
		}
	default:
		if !s.field {
			if k == "q" {
				*p = pane{}
			}
			return ""
		}
		if r := []rune(k); len(r) == 1 && r[0] >= ' ' && r[0] != 0x7f && len(p.typed) < 2000 {
			if p.key == "check" && p.rows != nil { // an answer is up: this is the next link
				p.typed = ""
			}
			p.typed += k
			fresh()
		}
	}
	return ""
}

// unblock lets a site through. Where that needs an administrator, the choice leaves the screen for the password.
func (a *App) unblock(p *pane, how string, width int) string {
	until := a.Now().Add(time.Hour)
	if how == "good" {
		until = time.Time{}
	}
	err := a.setAllowed(p.site, until, false, a.hostsFile())
	var root rootNeeded
	if errors.As(err, &root) {
		return "allow " + how + " " + p.site
	}
	site := p.site
	*p = pane{open: true, key: "allow", sel: -1}
	switch {
	case err != nil:
		p.rows = say(width, badRow, "Couldn't unblock "+site+": "+err.Error())
	case until.IsZero():
		p.rows = say(width, goodRow, "Unblocked "+site+" for good. Reload the page in a few seconds.")
	default:
		p.rows = say(width, goodRow, "Unblocked "+site+" until "+until.Local().Format("3:04 PM")+". Reload the page in a few seconds.")
	}
	return ""
}

// opens says whether an item is something to do on the right side.
func opens(key string) bool {
	return key == "who" || key == "check" || key == "allow" || key == "plan" || key == "help"
}

func (a *App) openPane(key string, st homeState) pane {
	p := pane{open: true, key: key, sel: -1}
	if key == "plan" || key == "help" || key == "check" && st.key == "" {
		p.sel = 0
	}
	return p
}

// ---------------------------------------------------------------------------------------------------------------
// Drawing

// sentences are what the upper box says, broken into lines, as much as fits in the rows there are. After the first, only
// whole sentences: half of one says nothing.
func (s *side) sentences(width, rows int) (all [][]string) {
	if s.hint != "" {
		rows--
	}
	for i, t := range s.say {
		lines := wrap(t, width)
		for i > 0 && len(lines) > rows {
			t = t[:strings.LastIndex("."+strings.TrimSuffix(t, "."), ".")]
			lines = wrap(t, width)
		}
		lines = lines[:min(len(lines), max(rows, 0))]
		for i, l := range lines { // a word can be wider than the box: a program's whole path on Windows
			lines[i] = clip(l, width)
		}
		rows -= len(lines)
		all = append(all, lines)
	}
	return all
}

// lines is how many rows the upper box needs under its title, up to most.
func (s *side) lines(width, most int) int {
	if s.field {
		return 2
	}
	n := 0
	for _, l := range s.sentences(width, most) {
		n += len(l)
	}
	if s.hint != "" {
		n++
	}
	return max(1, min(n, most))
}

// drawSide draws the two boxes in h rows, or one where there's no room for both.
func (c *canvas) drawSide(x, y, w, h int, s side, f screenFacts, turn float64) {
	up := 8
	if h < 15 {
		if up = 6; s.big != "" && !c.art {
			up = 7
		}
		if s.big != "" && h < 11 {
			up = h
		}
		if s.big == "" { // no taller than what's in it, so more of the list below shows
			up = min(up, 3+s.lines(w-6, up-3))
		}
	}
	c.panel(x, y, w, up, .8)
	in, right := x+3, x+w-3
	title := strings.ToUpper(s.title)
	if strings.HasPrefix(s.title, "privatize ") { // a command, as it's typed
		title = s.title
	}
	c.text(in, y+1, clip(title, right-in), inkWhite, true)
	hintAt := y + up - 2
	switch {
	case s.big != "":
		c.figures(in, y+2, right, s)
	case s.field:
		typed := []rune(f.pane.typed)
		row := y + 3
		if up < 8 {
			row = y + 2
		}
		tx := c.text(in, row, "› ", inkGreen, true)
		room := right - tx - 1
		if !f.pane.open || len(typed) == 0 {
			if f.pane.open {
				c.fill(tx, row, inkGreen)
				tx += 2
			}
			c.text(tx, row, clip(s.ghost, room-2), inkFaint, false)
		} else {
			if len(typed) > room {
				typed = typed[len(typed)-room:]
			}
			c.fill(c.text(tx, row, string(typed), inkWhite, true), row, inkGreen)
		}
		for i := range right - in {
			ink := edge
			if f.pane.open {
				ink = inkGreen
			}
			c.put(in+i, row+1, '─', mix(night, ink, .7))
		}
	default:
		row := y + 2
		for i, lines := range s.sentences(right-in, hintAt-row+1) {
			for _, l := range lines {
				c.text(in, row, l, []rgb{inkWhite, inkSoft}[min(i, 1)], false)
				row++
			}
		}
	}
	if s.hint != "" && hintAt > y+2 && (s.big == "" || up >= 8) && !(s.field && up < 8) {
		tx, hint := in, s.hint
		if short, _, ok := strings.Cut(hint, " ("); ok && len([]rune(hint)) > right-in-4 {
			hint = short
		}
		hint = clip(hint, right-in-4)
		if s.key != "" && c.art {
			tx = c.draw(in, hintAt, "k-"+s.key, one(inkSoft)) + 1
		} else if s.key != "" {
			tx = c.text(in, hintAt, s.key, inkGreen, true) + 2
		}
		c.text(tx, hintAt, hint, inkSoft, false)
	}
	if up == h {
		return
	}

	y, h = y+up, h-up
	c.panel(x, y, w, h, .8)
	ink := inkGreen
	if f.feed == nil && f.stats == nil {
		ink = inkFaint
	}
	if c.art {
		c.text(c.draw(in, y+1, "i-small", one(ink))+1, y+1, clip(strings.ToUpper(s.low), right-in-8), inkWhite, true)
		for i := range 3 {
			c.draw(right-3+i, y+1, "dash", one(mix(night, inkGreen, .55-.15*float64(i))))
		}
	} else {
		c.text(c.text(in, y+1, "●  ", ink, false), y+1, clip(strings.ToUpper(s.low), right-in-11), inkWhite, true)
		c.lights(right-6, y+1, 6, turn)
	}
	first, n := y+2, h-3
	if h >= 8 {
		for i := range right - in {
			c.put(in+i, y+2, '─', mix(night, edge, .6))
		}
		first, n = y+3, h-4
	}
	if s.bars != nil {
		c.chart(in, first, right-in, n, s.bars, f.hour)
		return
	}
	at, from := f.pane.picks(s.rows), 0
	chosen := -1
	if f.pane.open && f.pane.sel >= 0 && f.pane.sel < len(at) {
		chosen = at[f.pane.sel]
		from = max(0, min(chosen-n/2, len(s.rows)-n))
	} else if f.pane.open && len(at) == 0 {
		from = max(0, min(f.pane.top, len(s.rows)-n))
	}
	names := 0
	for _, r := range s.rows {
		if r.share > 0 {
			names = min(max(names, len([]rune(r.left))), (right-in)*2/5)
		}
	}
	for i, r := range s.rows[from:min(len(s.rows), from+n)] {
		row := first + i
		left, rightInk := inkWhite, inkSoft
		switch r.tone {
		case goodRow:
			left, rightInk = inkGreen, inkGreen
		case badRow:
			left = inkRed
		case quietRow:
			left = inkFaint
		}
		if from+i == chosen {
			for k := in - 1; k <= right; k++ {
				c.fill(k, row, inkGreen)
			}
			left, rightInk = inkDark, inkDark
		}
		if from > 0 && i == 0 {
			c.put(right+1, row, '↑', inkFaint)
		} else if i == n-1 && from+n < len(s.rows) {
			c.put(right+1, row, '↓', inkFaint)
		}
		if r.share > 0 {
			c.text(in, row, clip(r.left, names), left, from+i == chosen)
			c.text(right-len([]rune(r.right)), row, r.right, rightInk, true)
			if from+i != chosen {
				room := right - in - names - 12
				for k := range max(1, int(math.Round(r.share*float64(room)))) {
					c.put(in+names+2+k, row, '━', mix(inkGreen, inkDeep, float64(k)/float64(max(1, room))))
				}
			}
			continue
		}
		room := right - in
		if r.right != "" {
			t := clip(r.right, room*2/3)
			if len([]rune(r.left))+len([]rune(t))+2 > room && len([]rune(r.left)) < room/3 {
				t = clip(r.right, room-len([]rune(r.left))-2)
			}
			c.text(right-len([]rune(t)), row, t, rightInk, false)
			room -= len([]rune(t)) + 2
		}
		c.text(in, row, clip(r.left, room), left, r.tone == headRow || from+i == chosen)
	}
}

// figures is the big number and the ones beside it.
func (c *canvas) figures(in, y, right int, s side) {
	wide, icon := 24, 3
	if !c.art {
		wide, icon = 20, 0
	} else if artWidth(s.big) > right-in-wide-3 {
		wide, icon = 20, 0
	}
	room := right - in - wide - 3
	beside := room >= len(s.big)+1
	switch {
	case !beside:
		c.text(in, y+1, s.big, inkGreen, true)
		return
	case !c.art:
		c.number(in, y, room, s.big)
	case artWidth(s.big) <= room:
		x := in
		for _, r := range s.big {
			x = c.draw(x, y, string(r), one(inkGreen))
		}
	default:
		c.text(in, y+1, s.big, inkGreen, true)
	}
	tx := right - wide
	for i, t := range s.tiles[:min(3, len(s.tiles))] {
		c.put(tx-2, y+i, '│', edge)
		if m := tileMarks[t[1]]; icon > 0 && m != "" {
			c.draw(tx, y+i, "i-"+m, one(inkSoft))
		}
		c.text(tx+icon, y+i, t[1], inkSoft, false)
		c.text(right-len([]rune(t[0])), y+i, t[0], inkWhite, true)
	}
}

// chart is one bar for each hour of the day so far, with the last row for what they are.
func (c *canvas) chart(x, y, w, h int, hours []int64, now int) {
	hours = hours[:min(len(hours), now+1)]
	if len(hours) == 0 {
		return
	}
	rows := max(1, h-1)
	each := max(1, min(6, w/len(hours)))
	if !c.art {
		c.bars(x, y, w, rows, hours)
	} else {
		most := int64(1)
		for _, n := range hours {
			most = max(most, n)
		}
		for i, n := range hours {
			high := int(math.Round(float64(n) / float64(most) * float64(8*rows)))
			if n > 0 {
				high = max(1, high)
			}
			for k := range rows {
				key := "b"
				if k == 0 {
					key = "f"
				} else if high <= 8*k {
					break
				}
				l := strconv.Itoa(max(0, min(8, high-8*k)))
				for j := range max(1, each-1) {
					c.draw(x+i*each+j, y+rows-1-k, key+l+l, one(mix(rgb{88, 160, 92}, rgb{190, 255, 180}, float64(k)/float64(max(1, rows-1)))))
				}
			}
		}
	}
	end := x + len(hours)*each - 1
	from := c.text(x, y+h-1, "midnight", inkFaint, false)
	if end-3 > from+1 {
		c.text(end-3, y+h-1, "now", inkFaint, false)
	}
}

// me is who this computer is signed in as, asked at most every ten minutes.
func (a *App) me(key string) (*api.Me, error) {
	if a.meSeen != nil && a.meKey == key && a.Now().Sub(a.meAt) < 10*time.Minute {
		return a.meSeen, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	me, err := api.New(Version, key).Me(ctx)
	if err == nil {
		a.meSeen, a.meKey, a.meAt = me, key, a.Now()
	}
	return me, err
}
