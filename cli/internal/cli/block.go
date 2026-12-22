package cli

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/api"
	"github.com/theokayco/privatize/cli/internal/config"
	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/hosts"
	"github.com/theokayco/privatize/cli/internal/lookup"
	"github.com/theokayco/privatize/cli/internal/report"
)

func (a *App) block(args []string) int {
	f := a.newFlags("block", "block [on | off | status | update | add <address>...] [--no-scams] [--no-filter | --core | --full] [--hosts file] [--print] [--json]",
		`Blocks data collectors on this whole computer, for every app and browser. What you visit is never sent
anywhere.

  on       start blocking (free: the data-collector lists; CLI Pro adds the hourly scam list)
  off      stop: puts everything back as it was
  status   what's blocked now, and today's counts (the default)
  update   the same as on, with the newest lists; run it every hour to keep the scam list current
  add      add addresses to the block while it's on (live does this for data collectors that get through)
  page     on, off or status: show a page when a blocked site is opened, with buttons to unblock it
           (Mac and Linux, opt-in; it makes a certificate that exists only on this computer)

To unblock a site, for an hour or for good: privatize allow <site>.

On a Mac and on Linux, block works the way the Privatize app does: it starts the Privatize filter, a small
service on this computer that the system sends its address lookups to. The filter answers data collectors and
scam sites itself (0.0.0.0, so nothing goes out) and passes every other lookup on to your network's own DNS
server, unchanged. It blocks whole domains, so blocking taboola.com covers us-cds.taboola.com and every other
address under it, and its lists can be any size without slowing lookups down. It also catches data collectors
hiding under a site's own address (metrics.example.com pointing at Adobe's servers). The system starts it again
if it stops; if it keeps stopping, it puts lookups back by itself and falls back to the compact list below.

What the filter can't see: lookups an app or browser encrypts itself (DNS over HTTPS, iCloud Private Relay in
Safari) and lookups a VPN takes over. block status says when lookups go somewhere else. On Linux the filter
needs systemd-resolved (Ubuntu, Fedora and most others).

The hosts file instead (--no-filter, and where the filter can't run): block writes the compact list of
`+fmt.Sprint(len(data.Compact()))+` addresses that matter most to the system's hosts file (`+hosts.DefaultPath()+`). A hosts file blocks exact addresses
only and a big one slows every lookup down (measured on a Mac: the full lists froze lookups for 10 to 15
seconds after each change), so --full, which writes the full lists, isn't recommended. On Windows, block always
uses the hosts file, with the core list of about `+fmt.Sprint(len(data.Core()))+` of the most common data-collector addresses (--core
uses it anywhere). With the hosts file, the scam list isn't added (it's too big); privatize check still checks
links against it. The first time, privatize keeps a copy of your hosts file next to it (hosts.privatize-backup).
Your own lines are never changed. Sign-in pages and other addresses on the protected list are never blocked.

Changing how the computer looks addresses up needs an administrator: on a Mac or Linux run on, off and update
with sudo; on Windows, in Terminal opened as administrator. privatize live shows what's blocked and what gets
through, and blocks what gets through (add one yourself with: sudo privatize block add <address>). For every
device at home, see privatize sync.

Exit codes: 0 done, 3 the system couldn't be changed, 4 the scam list couldn't be downloaded.`,
		`  sudo privatize block on
  privatize block
  sudo privatize block off
  sudo privatize block on --no-scams
  sudo privatize block on --no-filter
  privatize block on --print > blocked.txt`).withJSON()
	noScams := f.Bool("no-scams", false, "block data collectors only, without the scam list (CLI Pro)")
	core := f.Bool("core", false, "only the core list of the most common data-collector addresses (always on Windows)")
	full := f.Bool("full", false, "with the hosts file: the full lists instead of the compact list (lookups slow down a lot with them)")
	noFilter := f.Bool("no-filter", false, "on a Mac or Linux: the compact list in the hosts file instead of the Privatize filter")
	path := f.String("hosts", "", "the hosts file to change (default "+hosts.DefaultPath()+")")
	printOnly := f.Bool("print", false, "print the lines on would add, and change nothing")
	quiet := f.Bool("quiet", false, "print only problems (for scheduled runs)")
	stdin := f.Bool("stdin", false, "with add: read addresses a line at a time, and print each one added")
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	if len(pos) > 1 && pos[0] != "add" && pos[0] != "page" {
		return a.usageError("block", "pick one of on, off, status, update, add or page")
	}
	if len(pos) >= 1 && pos[0] == "page" {
		sub := ""
		if len(pos) > 1 {
			sub = pos[1]
		}
		return a.blockPage(sub, *quiet)
	}
	sub := "status"
	if len(pos) >= 1 {
		sub = pos[0]
	}
	set := "full"
	switch {
	case runtime.GOOS == "windows" || *core:
		set = "core" // the full lists would freeze Windows' lookups for many minutes
	case !*full:
		set = "compact" // macOS stalls for seconds to a minute on a large hosts file, Linux reads it on every lookup
	}
	file := *path
	if file == "" {
		file = hosts.DefaultPath()
	}
	// The filter, unless the hosts file was asked for (or a hosts file named, as tests do).
	useF := useFilter() && !*noFilter && !*core && !*full && *path == "" && !*printOnly
	if useF && sub == "update" {
		if _, had := filter.LoadState(); !had {
			if c, err := os.ReadFile(file); err == nil {
				if info, on := hosts.Read(c); on && info.Core {
					useF = false // --core was chosen with on: update keeps it. Full lists move to the filter, which
					// holds them without slowing lookups (in the hosts file they froze Macs for up to a minute).
				}
			}
		}
	}
	if useFilter() && !useF && *path == "" && !*printOnly && (*noFilter || *core || *full) && (sub == "on" || sub == "off") && filter.Installed() {
		// The hosts file was asked for: the filter stops, so the two don't both block.
		if code := a.needRoot(sub); code >= 0 {
			return code
		}
		if err := filter.Uninstall(); err != nil {
			fmt.Fprintln(a.Err, "The Privatize filter couldn't be stopped:", err)
		} else if !*quiet {
			fmt.Fprintln(a.Out, "The Privatize filter is stopped and removed, since the hosts file was asked for.")
		}
	}
	if useF {
		if appBlocking() { // the Privatize app's VPN blocks already
			switch sub {
			case "on":
				return a.blockAppOn(file, blockOpts{quiet: *quiet})
			case "update":
				return a.blockAppOn(file, blockOpts{quiet: *quiet, updating: true})
			case "off":
				return a.blockAppOff(file, *quiet)
			case "status", "":
				return a.blockAppStatus(file, *f.json)
			case "add":
				fmt.Fprintf(a.Err, "The Privatize app blocks on %s; add addresses to its block list in the app.\n", thisComputerInText())
				return ExitInput
			}
		}
		switch sub {
		case "on":
			return a.blockFilterOn(file, blockOpts{scams: !*noScams, quiet: *quiet})
		case "update":
			return a.blockFilterOn(file, blockOpts{scams: !*noScams, quiet: *quiet, updating: true})
		case "off":
			if filter.Installed() {
				return a.blockFilterOff(file, *quiet)
			}
		case "status", "":
			if st, ok := filter.LoadState(); ok {
				return a.blockFilterStatus(st, *f.json)
			}
		case "add":
			if _, ok := filter.Active(); ok {
				return a.blockFilterAdd(pos[1:], *stdin, *quiet)
			}
		}
	}
	switch sub {
	case "on":
		return a.blockOn(file, blockOpts{scams: !*noScams, set: set, printOnly: *printOnly, quiet: *quiet})
	case "update":
		return a.blockOn(file, blockOpts{scams: !*noScams, set: set, printOnly: *printOnly, quiet: *quiet, updating: true})
	case "off":
		return a.blockOff(file, *quiet)
	case "status":
		return a.blockStatus(file, *f.json)
	case "add":
		return a.blockAdd(file, pos[1:], *stdin, *quiet)
	}
	return a.usageError("block", fmt.Sprintf("there's no %q: pick on, off, status or update", sub))
}

type blockOpts struct {
	scams, printOnly, quiet, updating bool
	retried                           bool   // blockOn read the file again because it changed
	set                               string // full, core or mac
}

// blockList is what on writes: the data-collector lists, minus protected names, plus the scam feed with CLI Pro.
type blockList struct {
	names      []string
	info       hosts.Info
	collectors int
	scams      int
	learned    []string // found by live on this computer; kept through on and update
	note       string   // said once, when the scam list isn't included
	protected  map[string]bool
}

func (a *App) blockList(content []byte, wantScams bool, set string, updating bool) (blockList, int) {
	s, _, err := data.Snapshot()
	if err != nil {
		return blockList{}, a.fail("block", err)
	}
	taken := hosts.Taken(content)
	protected := map[string]bool{}
	for _, p := range s.Protected {
		protected[p] = true
	}
	seen := map[string]bool{}
	bl := blockList{protected: protected}
	allowed, now := filter.LoadAllowed(), a.Now()
	isAllowed := func(h string) bool { _, ok := allowed.Until(h, now); return ok } // unblocked with privatize allow
	add := func(raw string) bool {
		h, ok := lookup.NormalizeHost(raw)
		if !ok || seen[h] || protected[h] || taken[h] || filter.SignIn(h) || lookup.IsIP(h) || !strings.Contains(h, ".") || isAllowed(h) {
			return false
		}
		seen[h] = true
		bl.names = append(bl.names, h)
		return true
	}
	switch set {
	case "core", "compact":
		names := data.Core()
		if set == "compact" {
			names = data.Compact()
		}
		for _, h := range names {
			if add(h) {
				bl.collectors++
			}
		}
	default:
		for _, list := range []string{"data-collectors-exact", "data-collectors"} {
			for _, h := range s.Lists[list] {
				if add(h) {
					bl.collectors++
				}
			}
		}
		// "taboola.com" in the list means everything under it, but a hosts file blocks only that exact address, so
		// the addresses trackers really use under those domains are written out one by one too.
		for _, h := range data.Subdomains() {
			if add(h) {
				bl.collectors++
			}
		}
	}
	bl.info = hosts.Info{Lists: s.ListVersion, Updated: a.Now(), Core: set == "core", Compact: set == "compact", OneLine: runtime.GOOS == "darwin"}
	if !wantScams {
		return bl, -1
	}
	if set != "full" {
		if _, source := a.client(); source != "" && !updating {
			bl.note = "The scam list is too big for the core list, so it isn't added."
			if set == "compact" {
				bl.note = "The scam list is too big for the compact list (it would slow every lookup down), so it isn't added. `privatize check` still checks links against it, and --full adds it."
			} else if runtime.GOOS == "windows" {
				bl.note = "The scam list is too big for a Windows hosts file, so it isn't added. `privatize check` still checks links against it."
			}
		}
		return bl, -1
	}
	c, source := a.client()
	if source == "" {
		if !updating {
			bl.note = "With CLI Pro, block also adds the hourly scam list (`privatize upgrade`, or `privatize login` if you have Pro in the Privatize app)."
		}
		return bl, -1
	}
	domains, version, err := c.Feed(a.ctx)
	if err != nil {
		var p *api.Problem
		if errors.As(err, &p) && (p.Code == "cli_pro_only" || p.Status == 401 || p.Status == 402 || p.Status == 403) {
			bl.note = "The scam list comes with CLI Pro, and this computer's key doesn't have it, so only data collectors are blocked."
			return bl, -1
		}
		fmt.Fprintln(a.Err, "The scam list couldn't be downloaded, so nothing was changed.")
		code := a.fail("block", err)
		fmt.Fprintln(a.Err, "Try again, or block data collectors only with --no-scams.")
		return bl, code
	}
	for _, h := range domains {
		if add(h) {
			bl.scams++
		}
	}
	bl.info.Feed = version
	if bl.info.Feed == "" {
		bl.info.Feed = "current"
	}
	return bl, -1
}

func (a *App) blockOn(file string, o blockOpts) int {
	wantScams, printOnly, quiet, updating := o.scams, o.printOnly, o.quiet, o.updating
	content, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) { // a system with no hosts file gets one
		return a.hostsProblem(file, err, "on")
	}
	if updating {
		old, ok := hosts.Read(content)
		if !ok {
			if !quiet {
				fmt.Fprintln(a.Out, "Blocking is off, so there's nothing to update. Start it with: "+a.adminCommand("block on"))
			}
			return ExitOK
		}
		wantScams = wantScams && old.Feed != ""
		if old.Core { // update keeps the core list; full lists become the compact one, as they slow lookups so
			o.set = "core"
		}
	}
	bl, code := a.blockList(content, wantScams, o.set, updating)
	if code >= 0 {
		return code
	}
	// Addresses live found on this computer stay blocked through on and update.
	taken := hosts.Taken(content)
	for _, h := range hosts.Learned(content) {
		if filter.SignIn(h) || taken[h] || bl.protected[h] {
			continue // protected since, or mapped by the owner since
		}
		if !slices.Contains(bl.names, h) {
			bl.names = append(bl.names, h)
			bl.learned = append(bl.learned, h)
		}
	}
	section := hosts.SectionLearned(bl.names, bl.learned, bl.info, hosts.UsesCRLF(content))
	if printOnly {
		_, _ = a.Out.Write(section)
		return ExitOK
	}
	if old, ok := hosts.Read(content); ok && old.Feed == bl.info.Feed && old.Lists == bl.info.Lists && old.Compact == bl.info.Compact && old.Core == bl.info.Core &&
		hosts.HasIPv6Lines(content) == !bl.info.OneLine && slices.Equal(hosts.Names(content), hosts.Names(section)) {
		// Nothing changed: leave the file alone (on Windows every change makes lookups wait while it's read again).
		if !quiet {
			fmt.Fprintf(a.Out, "Blocking is already on and current: %s.\n", n(old.Names, "address", "addresses"))
		}
		return ExitOK
	}
	if cur, err := os.ReadFile(file); err == nil && !bytes.Equal(cur, content) && !o.retried {
		// Changed while the lists were fetched (live added an address, or blocking was turned off): start again
		// from the file as it is now.
		o.retried = true
		return a.blockOn(file, o)
	}
	if err := hosts.Write(file, hosts.Replace(content, section)); err != nil {
		return a.hostsProblem(file, err, "on")
	}
	hosts.FlushDNS()
	if quiet {
		return ExitOK
	}
	what := fmt.Sprintf("%s that belong to data collectors", n(bl.collectors, "address", "addresses"))
	if bl.info.Core {
		what = fmt.Sprintf("the %s most common data-collector addresses", report.Number(bl.collectors))
	}
	if bl.info.Compact {
		what = fmt.Sprintf("the %s data-collector addresses that matter most", report.Number(bl.collectors))
	}
	if bl.scams > 0 {
		what += fmt.Sprintf(", and %s of scam sites", n(bl.scams, "address", "addresses"))
	}
	verb := "Now blocking"
	if updating {
		verb = "Updated: blocking"
	}
	fmt.Fprintf(a.Out, "%s %s, on this whole computer.\n", verb, what)
	fmt.Fprintln(a.Out, a.dim(fmt.Sprintf("Lists %s, in %s. Undo any time with: %s", bl.info.Lists, file, a.adminCommand("block off"))))
	if bl.note != "" {
		fmt.Fprintln(a.Out, bl.note)
	}
	if bl.scams > 0 && !updating {
		a.blockScheduleHelp()
	}
	return ExitOK
}

// blockAdd adds addresses to the block while it's on (`privatize block add`). With --stdin it reads addresses a line
// at a time until the input ends and prints each one it added: live runs it that way, once, as administrator.
func (a *App) blockAdd(file string, names []string, stream, quiet bool) int {
	if stream {
		return a.blockAddStream(file)
	}
	if len(names) == 0 {
		return a.usageError("block", "give one or more addresses to add")
	}
	added, err := a.addToBlock(file, names)
	if errors.Is(err, errBlockingOff) {
		if !quiet {
			fmt.Fprintln(a.Out, "Blocking is off. Start it first with: "+a.adminCommand("block on"))
		}
		return ExitUsage
	}
	if err != nil {
		return a.hostsProblem(file, err, "add")
	}
	if !quiet {
		if len(added) == 0 {
			fmt.Fprintln(a.Out, "Nothing to add: those are already blocked, protected, or not addresses.")
		} else {
			fmt.Fprintf(a.Out, "Added %s to the block.\n", n(len(added), "address", "addresses"))
		}
	}
	return ExitOK
}

func (a *App) blockAddStream(file string) int {
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(a.In)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	var batch []string
	flush := func() {
		if len(batch) == 0 {
			return
		}
		added, err := a.addToBlock(file, batch)
		batch = nil
		if err != nil {
			fmt.Fprintln(a.Err, err)
			return
		}
		for _, h := range added {
			fmt.Fprintln(a.Out, h)
		}
	}
	// The hosts file is large, and the system reads all of it again after every change, with lookups waiting
	// meanwhile. So the file is written at most every streamEvery: the first address soon, the rest gathered.
	var due <-chan time.Time
	last := time.Time{}
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				flush()
				return ExitOK
			}
			if l = strings.TrimSpace(l); l != "" {
				batch = append(batch, l)
			}
			if due == nil {
				due = time.After(max(time.Second, streamEvery-time.Since(last)))
			}
		case <-due:
			flush()
			last, due = time.Now(), nil
		}
	}
}

var errBlockingOff = errors.New("blocking is off")

// streamEvery is the least time between two writes of the hosts file while live blocks what gets through.
var streamEvery = 30 * time.Second

// addToBlock adds names to the block section, marked as learned so on and update keep them, and returns the ones
// it added. Protected addresses, names the owner mapped themselves and ones already blocked are left out.
func (a *App) addToBlock(file string, names []string) ([]string, error) {
	content, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	info, ok := hosts.Read(content)
	if !ok {
		return nil, errBlockingOff
	}
	s, _, err := data.Snapshot()
	if err != nil {
		return nil, err
	}
	protected := map[string]bool{}
	for _, p := range s.Protected {
		protected[p] = true
	}
	taken := hosts.Taken(content)
	all := hosts.Names(content)
	have := make(map[string]bool, len(all))
	for _, h := range all {
		have[h] = true
	}
	learned := hosts.Learned(content)
	info.OneLine = runtime.GOOS == "darwin"
	var added []string
	for _, raw := range names {
		h, ok := lookup.NormalizeHost(raw)
		if !ok || have[h] || protected[h] || taken[h] || filter.SignIn(h) || lookup.IsIP(h) || !strings.Contains(h, ".") {
			continue
		}
		have[h] = true
		all = append(all, h)
		learned = append(learned, h)
		added = append(added, h)
	}
	if len(added) == 0 {
		return nil, nil
	}
	if err := hosts.Write(file, hosts.Replace(content, hosts.SectionLearned(all, learned, info, hosts.UsesCRLF(content)))); err != nil {
		return nil, err
	}
	hosts.FlushNames()
	return added, nil
}

func (a *App) blockOff(file string, quiet bool) int {
	content, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) { // no hosts file: nothing is blocked
		return a.hostsProblem(file, err, "off")
	}
	info, ok := hosts.Read(content)
	if !ok {
		if !quiet {
			fmt.Fprintln(a.Out, "Blocking is already off.")
		}
		return ExitOK
	}
	if err := hosts.Write(file, hosts.Replace(content, nil)); err != nil {
		return a.hostsProblem(file, err, "off")
	}
	hosts.FlushDNS()
	if !quiet {
		fmt.Fprintf(a.Out, "Blocking is off. Removed %s from %s; nothing else in it changed.\n", n(info.Names, "address", "addresses"), file)
	}
	return ExitOK
}

func (a *App) blockStatus(file string, asJSON bool) int {
	content, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) { // no hosts file: nothing is blocked
		return a.hostsProblem(file, err, "status")
	}
	info, on := hosts.Read(content)
	newer := on && data.Current().ListVersion > info.Lists
	if asJSON {
		out := map[string]any{"on": on, "hosts": file}
		if on {
			out["names"] = info.Names
			out["list_version"] = info.Lists
			out["scam_feed"] = nilIfEmpty(info.Feed)
			out["updated_at"] = info.Updated.UTC().Format(time.RFC3339)
			out["newer_lists"] = newer
			out["core"] = info.Core
			out["compact"] = info.Compact
		}
		return a.writeJSON(out)
	}
	if !on {
		fmt.Fprintln(a.Out, "Blocking is off.")
		fmt.Fprintln(a.Out, "Block data collectors on this whole computer with: "+a.adminCommand("block on"))
		return ExitOK
	}
	what := "data collectors"
	if info.Core {
		what = "the core list of data collectors"
	}
	if info.Compact {
		what = "the compact list of data collectors"
	}
	if info.Feed != "" {
		what = "data collectors and scam sites"
	}
	fmt.Fprintf(a.Out, "Blocking is on: %s (%s), in %s.\n", n(info.Names, "address", "addresses"), what, file)
	fmt.Fprintln(a.Out, a.dim(fmt.Sprintf("Lists %s, updated %s.", info.Lists, info.Updated.Local().Format("2 Jan 2006 15:04"))))
	if newer {
		fmt.Fprintln(a.Out, "Newer lists are here: run "+a.adminCommand("block update")+".")
	} else if info.Feed != "" && a.Now().Sub(info.Updated) > 3*time.Hour {
		fmt.Fprintln(a.Out, "The scam list changes every hour; this one is older. Run "+a.adminCommand("block update")+", or schedule it:")
		a.blockScheduleHelp()
	}
	return ExitOK
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// adminCommand is how to run a privatize command as an administrator on this system.
func (a *App) adminCommand(cmd string) string {
	if runtime.GOOS == "windows" {
		return "`privatize " + cmd + "` (in Terminal opened as administrator)"
	}
	return "`sudo privatize " + cmd + "`"
}

func (a *App) hostsProblem(file string, err error, sub string) int {
	if errors.Is(err, hosts.ErrPermission) || errors.Is(err, os.ErrPermission) {
		if runtime.GOOS == "windows" {
			fmt.Fprintln(a.Err, "Changing the hosts file needs an administrator.")
			fmt.Fprintf(a.Err, "Open Terminal as administrator (right-click it, then Run as administrator) and run `privatize block %s` again.\n", sub)
		} else {
			fmt.Fprintf(a.Err, "Changing the hosts file needs an administrator. Run: sudo privatize block %s\n", sub)
		}
		return ExitInput
	}
	if errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(a.Err, "privatize block: there's no hosts file at %s.\n", file)
		return ExitInput
	}
	return a.fail("block", err)
}

// blockScheduleHelp says how to run block update every hour, as an administrator, with the CLI Pro licence.
func (a *App) blockScheduleHelp() {
	exe, err := os.Executable()
	if err != nil {
		exe = "privatize"
	}
	if p, err := exec.LookPath("privatize"); err == nil && filepath.IsAbs(p) {
		exe = p // a Homebrew upgrade moves the real file, not the link on PATH
	}
	w := a.Out
	fmt.Fprintln(w)
	fmt.Fprintln(w, a.bold("Keep the scam list current, every hour"))
	switch runtime.GOOS {
	case "windows":
		fmt.Fprintln(w, "  In Terminal opened as administrator:")
		fmt.Fprintf(w, "  schtasks /Create /SC HOURLY /RL HIGHEST /TN \"Privatize block\" /TR \"\\\"%s\\\" block update --quiet\"\n", exe)
	default:
		env := ""
		if d := config.KeyDir(); d != "" {
			env = "PRIVATIZE_CONFIG_DIR=" + quoteArg(d) + " "
		}
		fmt.Fprintln(w, "  In root's crontab (sudo crontab -e):")
		fmt.Fprintf(w, "  17 * * * * %s%s block update --quiet\n", env, quoteArg(exe))
		fmt.Fprintln(w, a.dim("  PRIVATIZE_CONFIG_DIR points the job at your CLI Pro licence, saved by `privatize login`."))
	}
}
