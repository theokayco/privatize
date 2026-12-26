package cli

// `privatize` on its own, in a terminal, opens a short menu for people who don't want to learn the commands, the way
// `claude` does. Every item runs the same command a script would; nothing is only reachable from the menu. Piped or
// with any argument, privatize behaves exactly as before.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"github.com/theokayco/privatize/cli/internal/filter"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/theokayco/privatize/cli/internal/api"
	"github.com/theokayco/privatize/cli/internal/config"
	"github.com/theokayco/privatize/cli/internal/hosts"
)

type homeItem struct{ key, label, about string }

type homeState struct {
	key      string
	pro      bool
	plan     string
	blocking bool
	names    int
	app      bool           // the Privatize app blocks
	stats    *filter.Status // the filter's counts for today, when it blocks
	since    int64          // when blocking was turned on, Unix seconds
}

// keyReader is the menu's view of the keyboard; prompts read whole lines from the same reader.
func (a *App) keyReader() *bufio.Reader {
	if a.keys == nil {
		a.keys = bufio.NewReader(a.In)
	}
	return a.keys
}

func (a *App) home() int {
	cfg, _ := config.Load()
	if key, _ := config.Key(); key == "" && !cfg.Welcomed {
		if quit := a.welcome(); quit {
			return ExitOK
		}
	}
	for {
		st := a.homeState()
		choice, ok := a.screenMenu(st, a.homeItems(st))
		if !ok {
			choice = a.menu(a.homeHeader(st), a.homeItems(st))
		}
		if choice == "quit" {
			return ExitOK
		}
		if choice == "refresh" {
			continue
		}
		if read := a.homeDo(choice, st); (read || !ok) && !a.pause() {
			return ExitOK
		}
	}
}

func (a *App) openLive() int {
	if a.OpenLive != nil {
		return a.OpenLive()
	}
	return a.Run([]string{"live"})
}

// welcome is the first screen on a computer that isn't signed in. Signing in is offered, never required.
func (a *App) welcome() (quit bool) {
	items := []homeItem{
		{"link", "Use Pro from the app", "Link it with your phone, no account"},
		{"email", "Sign in with email", "In your browser"},
		{"skip", "Skip for now", "Everything free works without signing in"},
	}
	choice, ok := a.screenMenu(a.homeState(), items)
	if !ok {
		var header []string
		if a.cardFits() {
			header = a.cardHeader([][2]string{{a.bold("Welcome") + a.dim(" · See and block the data collectors on this computer"), ""}})
		} else {
			header = a.box([]string{
				a.accent("◉") + " " + a.bold("Welcome to Privatize"),
				"",
				a.dim("  See and block the data collectors on this computer."),
			})
		}
		choice = a.menu(header, items)
	}
	if c, err := config.Load(); err == nil {
		c.Welcomed = true
		_ = config.Save(c)
	}
	switch choice {
	case "quit":
		return true
	case "link":
		a.signIn(loginQR)
	case "email":
		a.signIn(loginBrowser)
	}
	return false
}

func (a *App) signIn(how loginHow) {
	a.action(func() int { return a.browserLogin(how) })
}

func (a *App) homeState() homeState {
	s := homeState{plan: "Free"}
	s.key, _ = config.Key()
	if s.key != "" {
		s.plan = "Signed in"
		me, err := a.me(s.key)
		var p *api.Problem
		switch {
		case err == nil && me.Type == "cli" && me.ActiveUntil > a.Now().Unix():
			s.pro, s.plan = true, "Pro"
		case err == nil:
			s.plan = "Free, signed in"
		case errors.As(err, &p) && p.Status == 401:
			// The key no longer works (this computer was disconnected, say): offer to sign in again.
			s.plan, s.key = "Disconnected", ""
		}
	}
	if a.HostsFile == "" && useFilter() && appBlocking() {
		s.blocking, s.app = true, true
		return s
	}
	if a.HostsFile == "" {
		if on, entries, ok := filterBlocking(); ok {
			s.blocking, s.names = on, entries
			if c, got := filter.LoadStatus(); got && on {
				s.stats = &c
			}
			if f, got := filter.LoadState(); got {
				s.since = f.On
			}
			return s
		}
	}
	content, _ := os.ReadFile(a.hostsFile())
	info, on := hosts.Read(content)
	s.blocking, s.names = on, info.Names
	return s
}

func (a *App) hostsFile() string {
	if a.HostsFile != "" {
		return a.HostsFile
	}
	return hosts.DefaultPath()
}

// homeHeader is the box at the top, as `claude` opens with: who you are, and whether blocking is on.
func (a *App) homeHeader(st homeState) []string {
	blocking := a.dim("○ Blocking is off")
	if st.blocking {
		blocking = a.green("●") + " Blocking is on" + a.dim(" · "+n(st.names, "address", "addresses"))
		if st.app {
			blocking = a.green("●") + " Blocking is on" + a.dim(" · by the Privatize app")
		}
	}
	if a.cardFits() {
		if !st.blocking {
			blocking = a.dim("○") + " Blocking is off"
		}
		return a.cardHeader([][2]string{{blocking, a.planVersion(st)}})
	}
	plan := a.dim(st.plan + " plan")
	if st.plan == "Disconnected" {
		plan = a.dim("This computer was disconnected; sign in again")
	}
	if st.pro {
		plan = a.accent("Pro")
	}
	title := a.accent("◉") + " " + a.bold("Privatize") + a.dim("  "+Version)
	return a.box([]string{
		title,
		"",
		"  " + blocking,
		"  " + plan,
	})
}

// box draws lines in a rounded frame, like the one `claude` opens with. Without colour it's the same frame, plain.
func (a *App) box(lines []string) []string {
	width, _ := terminalSize()
	if a.Width > 0 {
		width = a.Width
	}
	inner := 44
	for _, l := range lines {
		inner = max(inner, visibleLen(l)+2)
	}
	inner = min(inner, max(20, width-6))
	out := []string{"", "  " + a.accent("╭"+strings.Repeat("─", inner+2)+"╮")}
	for _, l := range lines {
		if visibleLen(l) > inner {
			l = truncate(l, inner)
		}
		out = append(out, "  "+a.accent("│")+" "+l+strings.Repeat(" ", max(0, inner-visibleLen(l)))+" "+a.accent("│"))
	}
	return append(out, "  "+a.accent("╰"+strings.Repeat("─", inner+2)+"╯"))
}

func (a *App) homeItems(st homeState) []homeItem {
	var items []homeItem
	if liveSupported {
		about := "See the data collectors your apps connect to, as it happens"
		if st.blocking {
			about = "See what still gets through, with blocking on"
		}
		if st.app {
			about = "See what the Privatize app blocks, as it happens"
		}
		items = append(items, homeItem{"live", "Watch live", about})
	}
	switch {
	case st.app: // the app blocks: privatize can't turn that off, the app can
		items = append(items, homeItem{"app", "Open the app", "Blocking is on in the Privatize app; change it there"})
	case st.blocking:
		items = append(items, homeItem{"block", "Turn blocking off", "Everything goes back to how it was"},
			homeItem{"allow", "Unblock a site", "A link or site you need, for an hour or for good"})
	default:
		items = append(items, homeItem{"block", "Turn blocking on", "Block data collectors on this whole computer"})
	}
	check := "Is this link a scam?"
	if !st.pro {
		check += " (Pro)"
	}
	items = append(items,
		homeItem{"check", "Check a link", check},
		homeItem{"who", "Who is this?", "Type an address or a company"})
	if st.key == "" {
		items = append(items, homeItem{"plan", "Sign in", "Use Pro from the Privatize app, or your account"})
	} else {
		items = append(items, homeItem{"plan", "Your plan", "Pro, this computer, sign out"})
	}
	return append(items, homeItem{"help", "All commands", "For scripts and more options"}, homeItem{"quit", "Quit", ""})
}

// homeDo does what was chosen, and says whether it left something to read.
func (a *App) homeDo(choice string, st homeState) (read bool) {
	if what, ok := strings.CutPrefix(choice, "allow "); ok { // from the right side: "hour example.com"
		how, site, _ := strings.Cut(what, " ")
		args := []string{"allow", site}
		if how == "good" {
			args = append(args, "--always")
		}
		return a.admin(args...) != ExitOK
	}
	switch choice {
	case "live":
		return a.action(a.openLive) != ExitOK
	case "link":
		a.signIn(loginQR)
	case "email":
		a.signIn(loginBrowser)
	case "out":
		a.meSeen = nil
		return a.action(func() int { return a.Run([]string{"logout"}) }) != ExitOK
	case "block":
		sub := "on"
		if st.blocking {
			sub = "off"
		}
		// Turning blocking on goes straight to live, which then shows what still gets through.
		code := a.admin("block", sub)
		if code == ExitOK && sub == "on" && liveSupported && a.InIsTTY {
			fmt.Fprintln(a.Out)
			fmt.Fprintln(a.Out, a.dim("  Opening live, to show what still gets through. Press q to come back."))
			time.Sleep(1200 * time.Millisecond)
			code = a.action(a.openLive)
		}
		return code != ExitOK
	case "allow":
		a.action(a.homeAllow)
	case "app":
		if err := openPrivatizeApp(); err != nil {
			fmt.Fprintln(a.Out)
			fmt.Fprintln(a.Out, "  Open the Privatize app to turn blocking on or off.")
			return true
		}
		return false
	case "check":
		if link := a.ask("Paste a link to check: "); link != "" {
			a.action(func() int { return a.Run([]string{"check", link}) })
		}
	case "who":
		q := a.ask("Type an address (like graph.facebook.com) or a company (like Meta): ")
		switch {
		case q == "":
		case strings.Contains(q, ".") && !strings.Contains(q, " "):
			a.action(func() int { return a.Run([]string{"who", q}) })
		default:
			a.action(func() int { return a.Run([]string{"company", q}) })
		}
	case "plan":
		if st.key == "" {
			items := []homeItem{
				{"link", "Use Pro from the app", "Link this computer with your phone"},
				{"email", "Sign in with email", "In your browser"},
				{"back", "Back", ""},
			}
			choice, ok := a.screenMenu(st, items)
			if !ok {
				fmt.Fprintln(a.Out)
				choice = a.menu(nil, items)
			}
			switch choice {
			case "link":
				a.signIn(loginQR)
			case "email":
				a.signIn(loginBrowser)
			}
			return true
		}
		a.action(func() int { return a.Run([]string{"status"}) })
		fmt.Fprintln(a.Out)
		if a.menu(nil, []homeItem{{"back", "Back", ""}, {"out", "Sign out", "Disconnect this computer"}}) == "out" {
			a.action(func() int { return a.Run([]string{"logout"}) })
		}
	case "help":
		fmt.Fprintln(a.Out)
		a.usage(a.Out)
	}
	return true
}

// action runs a command with Ctrl-C of its own: it stops the command and comes back to the menu.
func (a *App) action(run func() int) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	old := a.ctx
	a.ctx = ctx
	defer func() { a.ctx = old }()
	fmt.Fprintln(a.Out)
	return run()
}

// admin runs a command that changes the system: through sudo on a Mac or Linux (the password prompt is sudo's own,
// privatize never sees it), and as it is where privatize already runs as an administrator.
func (a *App) admin(args ...string) int {
	if a.HostsFile != "" {
		args = append(args, "--hosts", a.HostsFile)
	}
	return a.action(func() int {
		elevate := a.Elevate
		if elevate == nil {
			elevate = func(args []string) (int, bool) { return runElevated(a.ctx, a.Out, args) }
		}
		if code, ran := elevate(args); ran {
			return code
		}
		return a.Run(args)
	})
}

// ask reads one line, shown as typed. Empty means never mind.
func (a *App) ask(prompt string) string {
	fmt.Fprint(a.Out, "\n  "+prompt)
	line, _ := a.keyReader().ReadString('\n')
	return strings.TrimSpace(line)
}

// pause waits after a command so its output can be read; false means quit.
func (a *App) pause() bool {
	fmt.Fprintln(a.Out)
	fmt.Fprintln(a.Out, a.dim("  Press Enter for the menu, or q to quit."))
	restore, err := a.raw()
	if err != nil {
		line, rerr := a.keyReader().ReadString('\n')
		return rerr == nil && strings.TrimSpace(strings.ToLower(line)) != "q"
	}
	defer restore()
	switch a.readKey() {
	case "q", "esc", "ctrl-c", "ctrl-d", "eof":
		return false
	}
	return true
}

func (a *App) raw() (func(), error) {
	if a.Raw != nil {
		return a.Raw()
	}
	return rawKeys()
}

// menu shows items to pick with the arrow keys and Enter, or by number. "quit" when the person leaves.
func (a *App) menu(header []string, items []homeItem) string {
	for _, h := range header {
		fmt.Fprintln(a.Out, h)
	}
	if a.card > 0 {
		fmt.Fprintln(a.Out, a.cardRow(""))
	} else {
		fmt.Fprintln(a.Out)
	}
	restore, err := a.raw()
	if err != nil {
		return a.menuByNumber(items)
	}
	defer restore()
	if a.Color {
		fmt.Fprint(a.Out, "\x1b[?25l") // hide the cursor while the menu is up
		defer fmt.Fprint(a.Out, "\x1b[?25h")
	}
	width, _ := terminalSize()
	if a.Width > 0 {
		width = a.Width
	}
	card := a.card
	defer func() { a.card = 0 }()
	extra := 2
	if card > 0 {
		extra = 3
	}
	sel := 0
	// A line wider than the window wraps, and the redraw (which moves up one row a line) would creep: cut it.
	fit := func(l string) string {
		if width > 0 {
			return truncate(l, width-1)
		}
		return l
	}
	draw := func(again bool) {
		if again && a.Color {
			fmt.Fprintf(a.Out, "\x1b[%dA", len(items)+extra)
		}
		for i, it := range items {
			if a.Color {
				fmt.Fprint(a.Out, "\r\x1b[K")
			}
			if card > 0 {
				fmt.Fprintln(a.Out, a.cardRow(a.barLine(i, it, i == sel, card+2)))
				continue
			}
			fmt.Fprintln(a.Out, fit(a.menuLine(i, it, i == sel, width)))
		}
		if card > 0 {
			fmt.Fprintln(a.Out, "\r\x1b[K"+a.cardBottom())
		}
		fmt.Fprintln(a.Out)
		fmt.Fprintln(a.Out, fit(a.dim("  ↑ ↓ to move, Enter to choose, q to quit")))
	}
	draw(false)
	for {
		k := a.readKey()
		switch k {
		case "up", "k":
			sel = (sel - 1 + len(items)) % len(items)
		case "down", "j", "tab":
			sel = (sel + 1) % len(items)
		case "enter":
			fmt.Fprintln(a.Out)
			return items[sel].key
		case "q", "esc", "ctrl-c", "ctrl-d", "eof":
			fmt.Fprintln(a.Out)
			return "quit"
		default:
			if d, err := strconv.Atoi(k); err == nil && d >= 1 && d <= len(items) {
				sel = d - 1
				draw(true)
				fmt.Fprintln(a.Out)
				return items[sel].key
			}
			continue
		}
		draw(true)
	}
}

func (a *App) menuLine(i int, it homeItem, selected bool, width int) string {
	num := fmt.Sprintf("%d.", i+1)
	label := fmt.Sprintf("%-20s", it.label)
	about := it.about
	room := width - 4 - 3 - 20 - 2 - 1
	if room < 12 {
		about = ""
	} else if utf8.RuneCountInString(about) > room {
		about = string([]rune(about)[:room-1]) + "…"
	}
	if selected {
		return "  " + a.accent("❯ "+num+" ") + a.accent(a.bold(label)) + "  " + a.dim(about)
	}
	return "    " + a.dim(num) + " " + label + "  " + a.dim(about)
}

// menuByNumber is the menu where keys can't be read one at a time (Windows, for now): type a number and Enter.
func (a *App) menuByNumber(items []homeItem) string {
	for i, it := range items {
		fmt.Fprintf(a.Out, "    %d. %-20s  %s\n", i+1, it.label, a.dim(it.about))
	}
	for {
		fmt.Fprint(a.Out, "\n  Type a number and press Enter (q to quit): ")
		line, err := a.keyReader().ReadString('\n')
		s := strings.TrimSpace(strings.ToLower(line))
		if err != nil && s == "" || s == "q" {
			return "quit"
		}
		if d, err := strconv.Atoi(s); err == nil && d >= 1 && d <= len(items) {
			return items[d-1].key
		}
	}
}

// readKey reads one key press: "up", "down", "enter", "esc", "ctrl-c", "eof" or the character typed.
func (a *App) readKey() string { return strings.ToLower(a.typedKey()) }

// typedKey is readKey with letters as they were typed.
func (a *App) typedKey() string {
	r := a.keyReader()
	b, err := r.ReadByte()
	if err != nil {
		return "eof"
	}
	switch b {
	case 0x1b:
		if r.Buffered() == 0 {
			return "esc"
		}
		c, _ := r.ReadByte()
		if c != '[' && c != 'O' {
			r.UnreadByte() // a key of its own, pressed right after
			return "esc"
		}
		d, _ := r.ReadByte()
		for d >= '0' && d <= '9' || d == ';' { // e.g. ESC [ 1 ; 5 A
			if d, err = r.ReadByte(); err != nil {
				return "other"
			}
		}
		switch d {
		case 'A':
			return "up"
		case 'B':
			return "down"
		}
		return "other"
	case '\r', '\n':
		return "enter"
	case '\t':
		return "tab"
	case 3:
		return "ctrl-c"
	case 4:
		return "ctrl-d"
	}
	return string(rune(b))
}

// typedKeys splits what one read gave: letters as typed (a paste is many), and the names readKey gives for the rest.
func typedKeys(s string) (out []string) {
	names := map[rune]string{'\r': "enter", '\n': "enter", '\t': "tab", 3: "ctrl-c", 4: "ctrl-d"}
	for s != "" {
		if s[0] == 0x1b {
			if len(s) < 3 || s[1] != '[' && s[1] != 'O' {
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
			continue
		}
		r, n := utf8.DecodeRuneInString(s)
		if name := names[r]; name != "" {
			out = append(out, name)
		} else {
			out = append(out, s[:n])
		}
		s = s[n:]
	}
	return out
}

// privatizeAppID is the Privatize Mac app's bundle identifier (an earlier name, kept by the App Store).
const privatizeAppID = "com.acific.vacuum"

// openPrivatizeApp brings the Privatize Mac app to the front. A variable so tests don't open it.
var openPrivatizeApp = func() error { return exec.Command("/usr/bin/open", "-b", privatizeAppID).Run() }

// homeAllow is the menu's "Unblock a site": pick one blocked in the last few minutes, or type one.
func (a *App) homeAllow() int {
	recent := recentBlocks()
	var names []string
	for _, r := range recent {
		if len(names) == 9 {
			break
		}
		names = append(names, r.Name)
	}
	fmt.Fprintln(a.Out)
	if len(names) > 0 {
		fmt.Fprintln(a.Out, "  Blocked in the last few minutes, newest first:")
		for i, r := range recent[:len(names)] {
			fmt.Fprintf(a.Out, "    %s %-40s %s\n", a.dim(fmt.Sprint(i+1)), r.Name, a.dim(agoText(a.Now(), r.Last)+whyText(r.Why)))
		}
	}
	prompt := "Type a site to unblock (Enter to go back): "
	if len(names) > 0 {
		prompt = "Type a number, or a site (Enter to go back): "
	}
	pick := a.ask(prompt)
	if pick == "" {
		return ExitOK
	}
	name := pick
	if i := int(pick[0] - '0'); len(pick) == 1 && i >= 1 && i <= len(names) {
		name = names[i-1]
	}
	if filter.CleanName(name) == "" {
		fmt.Fprintf(a.Out, "\n  %q isn't a site's address (like example.com).\n", name)
		return ExitInput
	}
	name = filter.CleanName(name)
	how := strings.ToLower(a.ask("Unblock " + name + " for 1 hour (Enter) or always (a)? "))
	args := []string{"allow", name}
	until := a.Now().Add(time.Hour)
	if strings.HasPrefix(how, "a") {
		args, until = append(args, "--always"), time.Time{}
	}
	fmt.Fprintln(a.Out)
	file := a.HostsFile
	if file == "" {
		file = hosts.DefaultPath()
	}
	err := a.setAllowed(name, until, false, file)
	var root rootNeeded
	switch {
	case errors.As(err, &root):
		return a.admin(args...) // it needs an administrator here: through sudo
	case err != nil:
		fmt.Fprintln(a.Out, "  Couldn't unblock it:", err)
		return ExitInput
	case until.IsZero():
		fmt.Fprintf(a.Out, "  Unblocked %s for good.\n", name)
	default:
		fmt.Fprintf(a.Out, "  Unblocked %s until %s. Reload the page in a few seconds.\n", name, until.Local().Format("3:04 PM"))
	}
	return ExitOK
}
