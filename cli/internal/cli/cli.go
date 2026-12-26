// Package cli is the privatize command. The list of commands is in init, below.
package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/theokayco/privatize/cli/internal/filter"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/theokayco/privatize/cli/internal/api"
	"github.com/theokayco/privatize/cli/internal/config"
)

// Exit codes.
const (
	ExitOK       = 0 // done
	ExitFound    = 1 // check: a link is listed; audit --fail-on matched
	ExitUsage    = 2 // wrong usage
	ExitInput    = 3 // a file couldn't be read
	ExitNetwork  = 4 // network or server problem
	ExitNeedsPro = 5 // needs CLI Pro or an API key, or the licence isn't active
	ExitStopped  = 130
)

// Version is set at build time with -ldflags "-X github.com/theokayco/privatize/cli/internal/cli.Version=…".
var (
	Version = "0.1.0-dev"
	Commit  = ""
	Date    = ""
)

// App holds what a command needs, so tests can run commands without a terminal.
type App struct {
	Out, Err io.Writer
	In       io.Reader
	InIsTTY  bool
	OutIsTTY bool
	Color    bool
	Now      func() time.Time
	ctx      context.Context
	// PollInterval and PollTimeout are for upgrade and login; tests shorten them.
	PollInterval, PollTimeout time.Duration
	OpenURL                   func(string) error

	// For the menu that plain `privatize` opens; tests set these.
	HostsFile string                          // the hosts file the menu reads and changes (default: the system's)
	art       bool                            // the menu's own font is there, so it can show artwork
	Raw       func() (func(), error)          // reads keys one at a time; returns what puts the terminal back
	Elevate   func(args []string) (int, bool) // runs a command as an administrator; false when it didn't run
	Width     int                             // the terminal's width, when not the real one
	Height    int                             // and its height
	keys      *bufio.Reader
	blockSeen *blockSeen
	logoShown bool    // the wordmark was shown this run
	card      int     // the menu sits in a card this wide inside (card.go)
	homeSel   string  // the menu's item when it was last open
	meSeen    *api.Me // who this computer is signed in as, for a while
	meKey     string
	meAt      time.Time
	noOffer   bool          // live doesn't offer to keep counting
	wantCount bool          // it was chosen already: no question, only what it does
	appRules  *filter.Rules // what the Privatize app's lists cover, for live while the app blocks
	blocker   *liveBlocker
	// OpenLive opens live from the menu; tests swap it, since live needs an administrator.
	OpenLive func() int

	args     []string // this command line, to run again as an administrator
	asked    bool     // the password was asked for already
	Releases string   // where update looks for releases (default: GitHub)
	Exe      string   // the file update replaces (default: this one)
}

type command struct {
	name, summary string
	run           func(a *App, args []string) int
	group         string
}

// The groups help shows, in order.
const (
	groupEvery = "This computer"
	groupLook  = "Who's behind it"
	groupLogs  = "Your home network and your code"
	groupPro   = "CLI Pro"
	groupSelf  = "privatize itself"
)

var commands []command

func init() {
	commands = []command{
		{"live", "Watch the companies this computer tries to reach, as it happens", (*App).live, groupEvery},
		{"block", "Block data collectors for every app and browser: on, off, status", (*App).block, groupEvery},
		{"count", "Keep counting while privatize is closed: on, off, status", (*App).count, groupEvery},
		{"allow", "Unblock a site, for an hour or for good", (*App).allow, groupEvery},
		{"who", "Name the company behind an address or link", (*App).who, groupLook},
		{"company", "What a company does and what it typically collects; no name lists them all", (*App).company, groupLook},
		{"scan", "Read a Pi-hole, AdGuard Home or router log and rank who your devices reach", (*App).scan, groupLogs},
		{"report", "Write a scan as a web page or CSV", (*App).report, groupLogs},
		{"watch", "Follow a log and say when a new data collector appears", (*App).watch, groupLogs},
		{"audit", "Find tracking SDKs and data-collector addresses in a project", (*App).audit, groupLogs},
		{"check", "Check links against scam lists, privately", (*App).check, groupPro},
		{"sync", "Keep a scam list for Pi-hole or AdGuard Home current", (*App).sync, groupPro},
		{"upgrade", "Get CLI Pro", (*App).upgrade, groupPro},
		{"login", "Connect this computer to your account, or to the Privatize app", (*App).login, groupSelf},
		{"logout", "Disconnect this computer", (*App).logout, groupSelf},
		{"status", "Show your plan and data", (*App).status, groupSelf},
		{"update", "Get the newest version", (*App).update, groupSelf},
		{"update-data", "Download the newest company map and lists", (*App).updateData, groupSelf},
		{"completion", "Finish commands with Tab in your shell", (*App).completion, groupSelf},
		{"version", "Show the version and the data version", (*App).version, groupSelf},
	}
}

// Main runs the CLI with the process's arguments and returns the exit code.
func Main(args []string) int {
	a := &App{Out: os.Stdout, Err: os.Stderr, In: os.Stdin, Now: time.Now, PollInterval: 2 * time.Second, PollTimeout: 30 * time.Minute}
	a.InIsTTY = isTTY(os.Stdin)
	a.OutIsTTY = isTTY(os.Stdout)
	a.Color = a.OutIsTTY && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" && consoleColors()
	if tidyArgs(args) {
		self := typedAs()
		if a.OutIsTTY {
			a.Out = &tidy{os.Stdout, windowWidth, self}
		}
		if isTTY(os.Stderr) {
			a.Err = &tidy{os.Stderr, windowWidth, self}
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	a.ctx = ctx
	return a.Run(args)
}

// Run runs one command line (without the program name).
func (a *App) Run(args []string) int {
	if a.ctx == nil {
		a.ctx = context.Background()
	}
	if a.Now == nil {
		a.Now = time.Now
	}
	var rest []string
	for _, x := range args {
		if x == "--no-color" {
			a.Color = false
			continue
		}
		rest = append(rest, x)
	}
	args = rest
	a.args = args
	if len(args) == 0 {
		if a.InIsTTY && a.OutIsTTY {
			return a.home()
		}
		a.usage(a.Out)
		return ExitOK
	}
	switch args[0] {
	case completeCommand: // what the Tab key asks; not listed
		return a.complete(args[1:])
	case "filter": // the lookup filter as the system runs it; not listed
		return a.filterCmd(args[1:])
	case "-h", "--help", "help":
		if len(args) > 1 {
			return a.Run([]string{args[1], "--help"})
		}
		a.usage(a.Out)
		return ExitOK
	case "-v", "--version":
		return a.version(nil)
	}
	for _, c := range commands {
		if c.name == args[0] {
			return c.run(a, args[1:])
		}
	}
	if code, ok := a.natural(args); ok {
		return code
	}
	fmt.Fprintf(a.Err, "privatize: there's no command %q.\n", args[0])
	if s := suggest(args[0]); s != "" {
		fmt.Fprintf(a.Err, "Did you mean `privatize %s`?\n", s)
	}
	fmt.Fprintln(a.Err, "Run `privatize --help` to see every command.")
	return ExitUsage
}

func suggest(s string) string {
	switch strings.ToLower(s) { // what people type for something that has another name
	case "on", "off":
		return "block " + strings.ToLower(s)
	case "unblock":
		return "allow"
	case "whois", "lookup":
		return "who"
	case "monitor", "start":
		return "live"
	}
	best, bestD := "", 3
	for _, c := range commands {
		if d := distance(s, c.name); d < bestD {
			best, bestD = c.name, d
		}
	}
	return best
}

func distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

func (a *App) usage(w io.Writer) {
	fmt.Fprintf(w, `%s

Usage: privatize <command> [options]
       privatize <address or company>    who that is
       privatize                         on its own, a menu

`, a.bold("privatize · See and block the data collectors on this computer."))
	for _, g := range []string{groupEvery, groupLook, groupLogs, groupPro, groupSelf} {
		title := g
		if g == groupPro {
			title += fmt.Sprintf(", %s a month or %s a year (included with Pro in the Privatize app)", config.CLIProMonthly, config.CLIProYearly)
		}
		fmt.Fprintln(w, a.bold(title))
		for _, c := range commands {
			if c.group == g {
				fmt.Fprintf(w, "  %-12s %s\n", c.name, c.summary)
			}
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, `Everything outside CLI Pro is free, with no account. who, scan, live, report and audit work fully offline: they
never send anything over the network. Every command takes --help; most take --json for output a program can read.

Exit codes: 0 done · 1 found something you asked to fail on · 2 wrong usage · 3 a file couldn't be read or changed
            4 network or server problem · 5 needs CLI Pro or an API key

Docs: %s
`, config.DocsURL)
}

// ---------------------------------------------------------------------------------------------------------------
// Flags

type flagSet struct {
	*flag.FlagSet
	usage    string
	about    string
	examples string
	json     *bool
	help     bool
}

func (a *App) newFlags(name, usage, about, examples string) *flagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	f := &flagSet{FlagSet: fs, usage: usage, about: about, examples: examples}
	fs.BoolVar(&f.help, "help", false, "show this help")
	fs.BoolVar(&f.help, "h", false, "show this help")
	return f
}

func (f *flagSet) withJSON() *flagSet {
	f.json = f.Bool("json", false, "print JSON instead of text")
	return f
}

// parse reads flags anywhere among the arguments ("scan pihole.log --top 5"). It returns the other arguments, or
// a non-negative exit code when the command should stop (help shown, or a usage error).
func (a *App) parse(f *flagSet, args []string) ([]string, int) {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		x := args[i]
		if x == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if len(x) > 1 && x[0] == '-' {
			flags = append(flags, x)
			name := strings.TrimLeft(x, "-")
			if strings.Contains(name, "=") {
				continue
			}
			if fl := f.Lookup(name); fl != nil {
				if bf, ok := fl.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
					continue
				}
				if i+1 < len(args) {
					i++
					flags = append(flags, args[i])
				}
			}
			continue
		}
		pos = append(pos, x)
	}
	if err := f.Parse(flags); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.help(f, a.Out)
			return nil, ExitOK
		}
		fmt.Fprintf(a.Err, "privatize %s: %s\n", f.Name(), strings.TrimPrefix(err.Error(), "flag provided but not defined: "))
		fmt.Fprintf(a.Err, "Run `privatize %s --help` for its options.\n", f.Name())
		return nil, ExitUsage
	}
	if f.help {
		a.help(f, a.Out)
		return nil, ExitOK
	}
	return pos, -1
}

func (a *App) help(f *flagSet, w io.Writer) {
	fmt.Fprintf(w, "Usage: privatize %s\n\n%s\n", f.usage, strings.TrimSpace(f.about))
	var names []string
	f.VisitAll(func(fl *flag.Flag) {
		if fl.Name != "h" && fl.Name != "help" {
			names = append(names, fl.Name)
		}
	})
	sort.Strings(names)
	if len(names) > 0 {
		fmt.Fprintln(w, "\nOptions:")
		for _, n := range names {
			fl := f.Lookup(n)
			arg := ""
			if bf, ok := fl.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
				arg = " " + argName(fl)
			}
			def := ""
			if fl.DefValue != "" && fl.DefValue != "false" && fl.DefValue != "0" && fl.DefValue != "[]" {
				def = " (default " + fl.DefValue + ")"
			}
			fmt.Fprintf(w, "  --%-20s %s%s\n", n+arg, fl.Usage, def)
		}
	}
	if f.examples != "" {
		fmt.Fprintf(w, "\nExamples:\n%s\n", strings.TrimRight(f.examples, "\n"))
	}
}

func argName(fl *flag.Flag) string {
	n, _ := flag.UnquoteUsage(fl)
	if n == "" {
		return "value"
	}
	return n
}

// listFlag collects a flag given several times or with commas.
type listFlag []string

func (l *listFlag) String() string { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error {
	for _, x := range strings.Split(v, ",") {
		if x = strings.TrimSpace(x); x != "" {
			*l = append(*l, x)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------------------------------------------
// Output

func (a *App) style(code, s string) string {
	if !a.Color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}
func (a *App) bold(s string) string  { return a.style("1", s) }
func (a *App) dim(s string) string   { return a.style("2", s) }
func (a *App) blue(s string) string  { return a.style("34", s) }
func (a *App) green(s string) string { return a.style("32", s) }

// accent is the green of the wordmark, for the menu's marks.
func (a *App) accent(s string) string { return a.style(fmt.Sprintf("38;5;%d", logoGreen), s) }

func visibleLen(s string) int {
	n, esc := 0, false
	for _, r := range s {
		switch {
		case r == '\x1b':
			esc = true
		case esc && (r == 'm' || r == 'G'):
			esc = false
		case !esc:
			n++
		}
	}
	return n
}

func truncate(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if visibleLen(s) <= n {
		return s
	}
	// Count only what shows: colour codes take no room, and cutting inside one would garble the rest.
	var b strings.Builder
	shown, styled := 0, false
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j < len(s) {
				j++
			}
			b.WriteString(s[i:j])
			styled = true
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if shown == n-1 {
			break
		}
		b.WriteRune(r)
		shown++
		i += size
	}
	b.WriteString("…")
	if styled {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}

// table prints aligned columns; right lists the columns aligned right.
func (a *App) table(w io.Writer, headers []string, rows [][]string, right ...int) {
	isRight := map[int]bool{}
	for _, r := range right {
		isRight[r] = true
	}
	width := make([]int, len(headers))
	for i, h := range headers {
		width[i] = visibleLen(h)
	}
	for _, row := range rows {
		for i, c := range row {
			if i < len(width) && visibleLen(c) > width[i] {
				width[i] = visibleLen(c)
			}
		}
	}
	line := func(cells []string, head bool) {
		var b strings.Builder
		b.WriteString("  ")
		for i, c := range cells {
			pad := strings.Repeat(" ", max(0, width[i]-visibleLen(c)))
			if head {
				c = a.dim(c)
			}
			if i == len(cells)-1 && !isRight[i] {
				b.WriteString(c)
				break
			}
			if isRight[i] {
				b.WriteString(pad + c)
			} else {
				b.WriteString(c + pad)
			}
			if i < len(cells)-1 {
				b.WriteString("  ")
			}
		}
		fmt.Fprintln(w, strings.TrimRight(b.String(), " "))
	}
	line(headers, true)
	for _, r := range rows {
		line(r, false)
	}
}

// fail prints an error calmly and returns its exit code.
func (a *App) fail(cmd string, err error) int {
	var p *api.Problem
	var ne *api.NetError
	switch {
	case errors.Is(err, context.Canceled):
		fmt.Fprintln(a.Err, "Stopped.")
		return ExitStopped
	case errors.As(err, &p):
		fmt.Fprintln(a.Err, p.Title)
		if p.Detail != "" {
			fmt.Fprintln(a.Err, p.Detail)
		}
		if p.Status == 429 && p.RetryAfter > 0 {
			fmt.Fprintf(a.Err, "Try again in %d seconds.\n", p.RetryAfter)
		}
		if p.RequestID != "" {
			fmt.Fprintln(a.Err, a.dim("Request id: "+p.RequestID+" (quote it if you write to us)"))
		}
		switch p.Status {
		case 401, 402, 403:
			return ExitNeedsPro
		}
		return ExitNetwork
	case errors.As(err, &ne):
		fmt.Fprintln(a.Err, ne.Error())
		return ExitNetwork
	case errors.Is(err, fs.ErrNotExist):
		fmt.Fprintf(a.Err, "privatize %s: %s\n", cmd, strings.TrimPrefix(err.Error(), "open "))
		return ExitInput
	default:
		fmt.Fprintf(a.Err, "privatize %s: %s\n", cmd, err)
		return ExitInput
	}
}

func (a *App) usageError(cmd, msg string) int {
	fmt.Fprintf(a.Err, "privatize %s: %s\nRun `privatize %s --help` for how to use it.\n", cmd, msg, cmd)
	return ExitUsage
}

func isTTY(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func osLabel() string { return runtime.GOOS + "/" + runtime.GOARCH }

// client makes an API client with the key from PRIVATIZE_API_KEY or the saved licence.
func (a *App) client() (*api.Client, string) {
	key, source := config.Key()
	return api.New(Version, key), source
}

func needsKey(a *App, what string) int {
	fmt.Fprintf(a.Err, "%s needs CLI Pro or an API key.\n", what)
	fmt.Fprintln(a.Err, "Have an account? Run `privatize login`.")
	fmt.Fprintf(a.Err, "Get CLI Pro (%s a month or %s a year) with `privatize upgrade`, or set PRIVATIZE_API_KEY to a key from %s.\n",
		config.CLIProMonthly, config.CLIProYearly, config.DashboardURL)
	return ExitNeedsPro
}
