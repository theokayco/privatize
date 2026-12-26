package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/theokayco/privatize/cli/internal/api"
	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/hosts"
	"github.com/theokayco/privatize/cli/internal/report"
)

// filterCmd is the lookup filter as the system runs it (`privatize filter run`). It isn't listed: block starts it.
func (a *App) filterCmd(args []string) int {
	if len(args) == 1 && (args[0] == "watch" || args[0] == "watch-count") { // live, through sudo
		path := filter.SocketPath()
		if args[0] == "watch-count" {
			path = filter.CounterSocket()
		}
		if err := filter.Relay(path, a.In, a.Out); err != nil {
			fmt.Fprintln(a.Err, "It isn't answering:", err)
			return ExitInput
		}
		return ExitOK
	}
	if len(args) == 1 && args[0] == "count" {
		return a.runCounter()
	}
	if len(args) != 1 || args[0] != "run" {
		fmt.Fprintln(a.Err, "privatize filter run is started by `sudo privatize block on`; there's nothing to run by hand.")
		return ExitUsage
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer cancel()
	var counts filter.Tally
	if ix, _, err := data.Index(); err == nil {
		t := newTally(ix, time.Now)
		t.Load(filter.Dir())
		t.setBlocking(1)
		counts = t
	}
	err := filter.Run(ctx, filter.RunOptions{
		Version:  Version,
		Tally:    counts,
		Rules:    filterRules,
		Describe: companyNamer(),
		Log:      a.Err,
		GaveUp: func(reason string) {
			// The system's lookups are back to how they were; the compact list in the hosts file keeps the most
			// common data collectors blocked until blocking is turned on again.
			quiet := &App{Out: a.Err, Err: a.Err, In: strings.NewReader(""), Now: time.Now, ctx: context.Background()}
			quiet.blockOn(hosts.DefaultPath(), blockOpts{set: "compact", quiet: true})
		},
	})
	if err != nil {
		fmt.Fprintln(a.Err, err)
		return ExitInput
	}
	return ExitOK
}

// filterRules is what the filter blocks: the data-collector lists (whole domains, as the app uses them), the scam
// list with CLI Pro, and what was added on this computer. Protected addresses are never blocked.
func filterRules() (*filter.Rules, error) {
	s, _, err := data.Snapshot()
	if err != nil {
		return nil, err
	}
	r := filter.NewRules()
	for _, h := range s.Lists["data-collectors"] {
		r.AddDomain(h, filter.WhyList)
	}
	for _, h := range data.KnownDomains() {
		r.AddDomain(h, filter.WhyList)
	}
	for _, h := range s.Lists["data-collectors-exact"] {
		r.AddExact(h, filter.WhyList)
	}
	for _, h := range readLines(filepath.Join(filter.Dir(), filter.ScamsFile)) {
		r.AddDomain(h, filter.WhyScam)
	}
	for _, h := range readLines(filepath.Join(filter.Dir(), filter.LearnedFile)) {
		r.AddLearned(h)
	}
	for _, p := range s.Protected {
		r.Protect(p)
	}
	return r, nil
}

func readLines(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

// useFilter says whether block runs the lookup filter: on a Mac or Linux, unless told to use the hosts file.
func useFilter() bool { return runtime.GOOS == "darwin" || runtime.GOOS == "linux" }

func (a *App) needRoot(sub string) int {
	if os.Geteuid() == 0 {
		return -1
	}
	if code, ran := a.asAdmin(a.args); ran {
		return code
	}
	fmt.Fprintf(a.Err, "Turning blocking %s changes how this computer looks addresses up, so it needs an administrator. Run: sudo privatize block %s\n",
		map[string]string{"on": "on", "update": "up to date", "off": "off", "add": "up"}[sub], sub)
	return ExitInput
}

// fetchScams downloads the scam list with CLI Pro. note says why it isn't there, when it isn't; code ≥ 0 stops.
func (a *App) fetchScams(updating bool) (domains []string, version, note string, code int) {
	c, source := a.client()
	if source == "" {
		if !updating {
			note = "With CLI Pro, block also blocks scam sites, from a list updated every hour (`privatize upgrade`, or `privatize login` if you have Pro in the Privatize app)."
		}
		return nil, "", note, -1
	}
	domains, version, err := c.Feed(a.ctx)
	if err != nil {
		var p *api.Problem
		if errors.As(err, &p) && (p.Code == "cli_pro_only" || p.Status == 401 || p.Status == 402 || p.Status == 403) {
			return nil, "", "The scam list comes with CLI Pro, and this computer's key doesn't have it, so only data collectors are blocked.", -1
		}
		fmt.Fprintln(a.Err, "The scam list couldn't be downloaded, so nothing was changed.")
		code := a.fail("block", err)
		fmt.Fprintln(a.Err, "Try again, or block data collectors only with --no-scams.")
		return nil, "", "", code
	}
	if version == "" {
		version = "current"
	}
	return domains, version, "", -1
}

// blockFilterOn turns the filter on (or brings it up to date). If the filter can't run here, it falls back to the
// compact list in the hosts file, as 1.5.4 did, and says why.
func (a *App) blockFilterOn(file string, o blockOpts) int {
	sub := "on"
	if o.updating {
		sub = "update"
	}
	if code := a.needRoot(sub); code >= 0 {
		return code
	}
	content, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return a.hostsProblem(file, err, sub)
	}
	oldInfo, hostsOn := hosts.Read(content)
	st, had := filter.LoadState()
	if o.updating && !had && !hostsOn {
		if !o.quiet {
			fmt.Fprintln(a.Out, "Blocking is off, so there's nothing to update. Start it with: "+a.adminCommand("block on"))
		}
		return ExitOK
	}
	if err := filter.Supported(); err != nil {
		return a.filterFallback(file, o, err)
	}
	wantScams := o.scams
	if o.updating {
		wantScams = wantScams && (st.Scams != "" || oldInfo.Feed != "")
	}
	var scams []string
	scamVersion, note := "", ""
	if wantScams {
		var code int
		if scams, scamVersion, note, code = a.fetchScams(o.updating); code >= 0 {
			return code
		}
	}
	// Up to date already (the hourly update, say): the running filter reads a new scam list by itself, so it
	// isn't restarted and lookups don't pause.
	if had && st.GaveUp == "" && st.Version == Version && filter.Running() {
		if ok, _ := filter.Pointed(); !ok {
			filter.Repoint() // something changed the settings; a VPN that takes lookups keeps them anyway
		}
		{
			if scams != nil {
				filter.WriteScams(scams, scamVersion)
			} else if !o.scams {
				filter.WriteScams(nil, "")
			}
			a.removeHostsSection(file, content, hostsOn, o.quiet)
			if !o.quiet {
				if o.updating {
					fmt.Fprintln(a.Out, "Blocking is up to date.")
				} else {
					fmt.Fprintln(a.Out, "Blocking is already on.")
				}
				a.filterSummary()
			}
			return ExitOK
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return a.fail("block", err)
	}
	if !o.quiet {
		fmt.Fprintf(a.Out, "Starting the Privatize filter on %s…\n", thisComputerInText())
	}
	err = filter.Install(filter.InstallOptions{Version: Version, Exe: exe, Scams: scams, ScamVersion: scamVersion,
		NoScams: !o.scams || (wantScams && scams == nil), Learned: hosts.Learned(content)})
	if err != nil {
		return a.filterFallback(file, o, err)
	}
	a.removeHostsSection(file, content, hostsOn, o.quiet)
	if o.quiet {
		return ExitOK
	}
	verb := "Now blocking"
	if o.updating {
		verb = "Updated: blocking"
	}
	fmt.Fprintf(a.Out, "%s data collectors on %s, for every app and browser, the way the Privatize app does.\n", verb, thisComputerInText())
	a.filterSummary()
	fmt.Fprintln(a.Out, a.dim("A small Privatize filter on "+thisComputerInText()+" checks each lookup; what you visit is never sent anywhere."))
	fmt.Fprintln(a.Out, a.dim("Undo any time with: "+a.adminCommand("block off")))
	if note != "" {
		fmt.Fprintln(a.Out, note)
	}
	if scams != nil && !o.updating {
		a.blockScheduleHelp()
	}
	return ExitOK
}

// filterSummary says what the filter blocks, from its own count.
func (a *App) filterSummary() {
	var s filter.Status
	for i := 0; i < 20; i++ { // the filter writes its count as it starts
		if got, ok := filter.LoadStatus(); ok && got.Version == Version && got.Rules > 0 {
			s = got
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if s.Rules == 0 {
		return
	}
	what := fmt.Sprintf("%s data-collector domains and addresses, with every address under each domain", report.Number(s.Rules-s.Scams-s.Learned))
	if s.Scams > 0 {
		what += fmt.Sprintf(", %s scam sites", report.Number(s.Scams))
	}
	if s.Learned > 0 {
		what += fmt.Sprintf(", and %s found on %s", n(s.Learned, "address", "addresses"), thisComputerInText())
	}
	fmt.Fprintln(a.Out, "Blocking "+what+".")
}

// removeHostsSection takes out what an older privatize put in the hosts file: the filter does the blocking now.
func (a *App) removeHostsSection(file string, content []byte, on, quiet bool) {
	if !on {
		return
	}
	if err := hosts.Write(file, hosts.Replace(content, nil)); err != nil {
		fmt.Fprintln(a.Err, "The old block list is still in the hosts file:", err)
		return
	}
	filter.FlushCache()
	if !quiet {
		fmt.Fprintf(a.Out, "The list an older privatize wrote in %s isn't needed any more, so it was removed.\n", file)
	}
}

// filterFallback blocks with the compact list in the hosts file, when the filter can't run.
func (a *App) filterFallback(file string, o blockOpts, why error) int {
	if !o.quiet {
		reason := why.Error()
		if errors.Is(why, filter.ErrUnsupported) {
			reason = strings.TrimPrefix(reason, filter.ErrUnsupported.Error()+": ")
		}
		fmt.Fprintf(a.Out, "The Privatize filter can't run here (%s), so blocking uses the compact list in the hosts file instead.\n", reason)
	}
	o.set = "compact"
	o.updating = false // the filter was on: the compact list must go in, not "nothing to update"
	return a.blockOn(file, o)
}

func (a *App) blockFilterOff(file string, quiet bool) int {
	if code := a.needRoot("off"); code >= 0 {
		return code
	}
	err := filter.Uninstall()
	if err != nil {
		fmt.Fprintln(a.Err, "Something didn't go back as it was:", err)
		fmt.Fprintln(a.Err, "The filter is stopped. Run "+a.adminCommand("block off")+" again to put the rest back.")
	} else if !quiet {
		fmt.Fprintf(a.Out, "Blocking is off. The Privatize filter is stopped and removed, and %s looks addresses up as it did before.\n", thisComputerInText())
	}
	if content, rerr := os.ReadFile(file); rerr == nil {
		if _, on := hosts.Read(content); on { // the compact list, from 1.5.4 or a filter that gave up
			if code := a.blockOff(file, quiet); code != ExitOK {
				return code
			}
		}
	}
	if err != nil {
		return ExitInput
	}
	return ExitOK
}

// blockFilterStatus says how blocking is doing: the filter's own counts for today.
func (a *App) blockFilterStatus(st filter.State, asJSON bool) int {
	running := filter.Running()
	reached, where := filter.Pointed()
	s, _ := filter.LoadStatus()
	if asJSON {
		out := map[string]any{"on": st.GaveUp == "", "mode": "filter", "running": running, "lookups_go_to_filter": reached,
			"block_page": st.Page, "unblocked": len(filter.LoadAllowed()),
			"entries": s.Rules, "scam_entries": s.Scams, "learned": s.Learned, "lookups_today": s.Lookups,
			"blocked_today": s.Blocked, "version": s.Version, "gave_up": nilIfEmpty(st.GaveUp)}
		return a.writeJSON(out)
	}
	if st.GaveUp != "" {
		fmt.Fprintf(a.Out, "The Privatize filter stopped by itself (%s), and %s looks addresses up as before.\n", st.GaveUp, thisComputerInText())
		fmt.Fprintln(a.Out, "Until it's back, the compact list in the hosts file blocks the most common data collectors. Turn the filter on again with: "+a.adminCommand("block on"))
		return ExitOK
	}
	fmt.Fprintf(a.Out, "Blocking is on: the Privatize filter checks every lookup on %s.\n", thisComputerInText())
	if s.Lookups > 0 {
		fmt.Fprintf(a.Out, "Today: %s, %s of them blocked.\n", n(int(s.Lookups), "lookup", "lookups"), report.Number(int(s.Blocked)))
	}
	if s.Rules > 0 {
		what := fmt.Sprintf("%s data-collector domains and addresses", report.Number(s.Rules-s.Scams-s.Learned))
		if s.Scams > 0 {
			what += fmt.Sprintf(", %s scam sites", report.Number(s.Scams))
		}
		if s.Learned > 0 {
			what += fmt.Sprintf(", %s found on %s", n(s.Learned, "address", "addresses"), thisComputerInText())
		}
		fmt.Fprintln(a.Out, a.dim("Blocking "+what+". On since "+time.Unix(st.On, 0).Local().Format("2 Jan 2006 15:04")+"."))
	}
	switch {
	case !running:
		fmt.Fprintln(a.Out, "The filter isn't answering right now; "+map[string]string{"darwin": "macOS", "linux": "systemd"}[runtime.GOOS]+" starts it again by itself. If it stays like this, run "+a.adminCommand("block on")+" again.")
	case !reached && where != "":
		fmt.Fprintf(a.Out, "Lookups go to %s right now, not to the filter (a VPN, or another app that filters lookups?), so they aren't checked.\n", where)
	}
	if s.Version != "" && s.Version != Version {
		fmt.Fprintln(a.Out, "The filter is privatize "+s.Version+"; to run this one ("+Version+"), run "+a.adminCommand("block update")+".")
	}
	if al := filter.LoadAllowed(); len(al) > 0 {
		fmt.Fprintf(a.Out, "%s unblocked; see them with: privatize allow\n", n(len(al), "site", "sites"))
	}
	if st.Page {
		fmt.Fprintln(a.Out, a.dim("The block page is on: a blocked site you open says so, with buttons to unblock it."))
	} else {
		fmt.Fprintln(a.Out, a.dim("Unblock a site with: privatize allow <site>. For a page when a blocked site opens: "+a.adminCommand("block page on")))
	}
	return ExitOK
}

// blockFilterAdd adds addresses while the filter runs. With --stdin it reads them a line at a time and prints each
// one added (live's blocker does that when blocking was turned on after live started).
func (a *App) blockFilterAdd(names []string, stream, quiet bool) int {
	c, err := filter.Dial()
	if err != nil {
		fmt.Fprintln(a.Err, "The Privatize filter isn't answering:", err)
		return ExitInput
	}
	defer c.Close()
	if !stream && len(names) == 0 {
		return a.usageError("block", "give one or more addresses to add")
	}
	added := 0
	wait := func(d time.Duration) {
		for end := time.After(d); ; {
			select {
			case e, ok := <-c.Events:
				if !ok {
					return
				}
				if e.Kind == "added" {
					added++
					if stream {
						fmt.Fprintln(a.Out, e.Name)
					}
				}
			case <-end:
				return
			}
		}
	}
	if stream {
		lines := make(chan string)
		go func() {
			sc := bufio.NewScanner(a.In)
			for sc.Scan() {
				lines <- sc.Text()
			}
			close(lines)
		}()
		for {
			select {
			case l, ok := <-lines:
				if !ok {
					wait(time.Second)
					return ExitOK
				}
				if f := strings.Fields(l); len(f) > 0 {
					c.Add(f)
				}
			case e, ok := <-c.Events:
				if !ok {
					return ExitInput
				}
				if e.Kind == "added" {
					fmt.Fprintln(a.Out, e.Name)
				}
			}
		}
	}
	if err := c.Add(names); err != nil {
		return a.fail("block", err)
	}
	wait(1500 * time.Millisecond)
	if !quiet {
		if added == 0 {
			fmt.Fprintln(a.Out, "Nothing to add: those are already blocked, protected, or not addresses.")
		} else {
			fmt.Fprintf(a.Out, "Added %s to the block.\n", n(added, "address", "addresses"))
		}
	}
	return ExitOK
}
