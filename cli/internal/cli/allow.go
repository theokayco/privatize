package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/hosts"
	"github.com/theokayco/privatize/cli/internal/lookup"
)

// allow is `privatize allow`: unblock a site for a while or for good, see what's unblocked, block it again.
func (a *App) allow(args []string) int {
	f := a.newFlags("allow", "allow [site] [--for 1h | --always] [--remove] [--json]",
		`Unblocks a site that blocking stopped: a link that went through a data collector, say, or a site you trust.
It covers every address under it (example.com unblocks www.example.com). It takes effect within seconds.

  privatize allow                   what's unblocked now, and what was blocked in the last few minutes
  privatize allow example.com       unblock it for an hour
  privatize allow example.com --always
  privatize allow example.com --remove   block it again

On a Mac, people who can use sudo don't need their password for this while the Privatize filter is on;
otherwise it asks for it (in a script, run it with sudo). With the hosts file, a site unblocked for a while is blocked again the next time
block update runs. While the Privatize app blocks, unblock sites in the app. Scam sites can be unblocked here
too, but think twice.`,
		`  privatize allow
  privatize allow click.example-mail.com
  privatize allow example.com --for 30m
  privatize allow example.com --always
  privatize allow example.com --remove`).withJSON()
	dur := f.Duration("for", time.Hour, "how long to unblock it")
	always := f.Bool("always", false, "unblock it for good")
	remove := f.Bool("remove", false, "block it again")
	path := f.String("hosts", "", "the hosts file (default "+hosts.DefaultPath()+")")
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	if len(pos) > 1 {
		return a.usageError("allow", "give one site at a time")
	}
	if appBlocking() {
		fmt.Fprintf(a.Err, "The Privatize app is blocking on %s; unblock sites in the app.\n", thisComputerInText())
		return ExitInput
	}
	file := *path
	if file == "" {
		file = hosts.DefaultPath()
	}
	if len(pos) == 0 {
		return a.allowList(*f.json)
	}
	name := filter.CleanName(pos[0])
	if name == "" {
		return a.usageError("allow", fmt.Sprintf("%q isn't a site's address (like example.com)", pos[0]))
	}
	if filter.SignIn(name) {
		fmt.Fprintf(a.Out, "%s is a sign-in address, which is never blocked.\n", name)
		return ExitOK
	}
	var until time.Time
	if !*always {
		if *dur < time.Minute || *dur > 30*24*time.Hour {
			return a.usageError("allow", "--for takes from 1m to 720h (30 days); for good, use --always")
		}
		until = a.Now().Add(*dur)
	}
	if !*remove {
		if ix, _, err := data.Index(); err == nil {
			if r := ix.Resolve(name); r.Kind == "scam" {
				fmt.Fprintf(a.Err, "%s\n", a.style("33", name+" is on a scam list: it may try to take passwords or money."))
			}
		}
	}
	err := a.setAllowed(name, until, *remove, file)
	if err != nil {
		var root rootNeeded
		if errors.As(err, &root) {
			if code, ran := a.asAdmin(a.args); ran {
				return code
			}
			fmt.Fprintf(a.Err, "Unblocking changes what this computer blocks, so it needs an administrator. Run: %s\n", a.adminCommand(strings.Join(append([]string{"allow"}, args...), " ")))
			return ExitInput
		}
		fmt.Fprintln(a.Err, "Couldn't unblock it:", err)
		return ExitInput
	}
	if *f.json {
		u := any(nil)
		if !until.IsZero() && !*remove {
			u = until.Unix()
		}
		return a.writeJSON(map[string]any{"site": name, "allowed": !*remove, "until": u})
	}
	switch {
	case *remove:
		fmt.Fprintf(a.Out, "%s is blocked again (if it's on the lists).\n", name)
	case until.IsZero():
		fmt.Fprintf(a.Out, "Unblocked %s for good. Block it again with: privatize allow %s --remove\n", name, name)
	default:
		fmt.Fprintf(a.Out, "Unblocked %s until %s. Reload the page in a few seconds.\n", name, until.Local().Format("3:04 PM"))
	}
	if !filterOn() && !*remove && !until.IsZero() {
		fmt.Fprintln(a.Out, a.dim("With the hosts file, it's blocked again the next time block update runs after that."))
	}
	return ExitOK
}

// rootNeeded: the change needs an administrator.
type rootNeeded struct{}

func (rootNeeded) Error() string { return "needs an administrator" }

// filterOn says whether the Privatize filter is on and answering.
func filterOn() bool {
	if !useFilter() {
		return false
	}
	_, on := filter.Active()
	return on && filter.Running()
}

// setAllowed unblocks name until a time (zero: for good), or blocks it again: through the running filter when it's
// on, otherwise in the allowed file and the hosts file.
func (a *App) setAllowed(name string, until time.Time, remove bool, file string) error {
	return a.changeAllowed(name, until, remove, file, true)
}

// changeAllowed is setAllowed; with wait, it returns once this computer's lookups give the new answer.
func (a *App) changeAllowed(name string, until time.Time, remove bool, file string, wait bool) error {
	if filterOn() {
		conn, err := filter.Dial()
		if err == nil {
			defer conn.Close()
			kind := "allowed"
			if remove {
				kind = "unallowed"
				err = conn.Unallow(name)
			} else {
				err = conn.Allow(name, until)
			}
			if err == nil {
				err = conn.WaitFor(kind, name, 3*time.Second)
			}
			if err == nil && wait {
				settle(name, remove)
			}
			return err
		}
		if os.Geteuid() != 0 && (errors.Is(err, os.ErrPermission) || strings.Contains(err.Error(), "permission denied")) {
			return rootNeeded{}
		}
		if os.Geteuid() != 0 {
			return err
		}
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		return rootNeeded{}
	}
	al := filter.LoadAllowed()
	if remove {
		for n := range al {
			if n == name || strings.HasSuffix(n, "."+name) {
				delete(al, n)
			}
		}
	} else {
		u := int64(0)
		if !until.IsZero() {
			u = until.Unix()
		}
		al[name] = u
	}
	if err := filter.SaveAllowed(al); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return rootNeeded{}
		}
		return err
	}
	// The hosts file, if privatize blocks with it: written again without (or with) the site.
	if c, err := os.ReadFile(file); err == nil {
		if info, on := hosts.Read(c); on {
			set := "compact"
			if info.Core {
				set = "core"
			}
			quiet := &App{Out: a.Err, Err: a.Err, In: strings.NewReader(""), Now: a.Now, ctx: a.ctx, HostsFile: a.HostsFile}
			if code := quiet.blockOn(file, blockOpts{set: set, quiet: true, updating: true}); code != ExitOK {
				return errors.New("the hosts file couldn't be written again")
			}
		}
	}
	filter.FlushCache()
	return nil
}

// recentBlocks asks the running filter what it blocked lately (nil when it isn't on, or can't be asked).
func recentBlocks() []filter.Recent {
	if !filterOn() {
		return nil
	}
	conn, err := filter.Dial()
	if err != nil {
		return nil
	}
	defer conn.Close()
	r, _ := conn.Recent(2 * time.Second)
	return r
}

// allowList shows what's unblocked, and what was blocked lately.
func (a *App) allowList(asJSON bool) int {
	al := filter.LoadAllowed()
	recent := recentBlocks()
	if asJSON {
		var sites []map[string]any
		for _, n := range al.Names() {
			var u any
			if al[n] != 0 {
				u = al[n]
			}
			sites = append(sites, map[string]any{"site": n, "until": u})
		}
		var rec []map[string]any
		for _, r := range recent {
			rec = append(rec, map[string]any{"site": r.Name, "why": r.Why, "last": r.Last / 1000, "times": r.Times})
		}
		return a.writeJSON(map[string]any{"allowed": sites, "recently_blocked": rec})
	}
	if len(al) == 0 {
		fmt.Fprintln(a.Out, "Nothing is unblocked.")
	} else {
		fmt.Fprintln(a.Out, a.bold("Unblocked"))
		for _, n := range al.Names() {
			when := "for good"
			if al[n] != 0 {
				when = "until " + time.Unix(al[n], 0).Local().Format("3:04 PM")
			}
			fmt.Fprintf(a.Out, "  %-40s %s\n", n, a.dim(when))
		}
	}
	if len(recent) > 0 {
		fmt.Fprintln(a.Out)
		fmt.Fprintln(a.Out, a.bold("Blocked lately"))
		for i, r := range recent {
			if i == 12 {
				break
			}
			fmt.Fprintf(a.Out, "  %-40s %s\n", r.Name, a.dim(agoText(a.Now(), r.Last)+whyText(r.Why)))
		}
	}
	fmt.Fprintln(a.Out)
	fmt.Fprintln(a.Out, a.dim("Unblock one for an hour with: privatize allow <site>   (--always for good)"))
	return ExitOK
}

// agoText is "just now", "2 min ago" or "1 h ago".
func agoText(now time.Time, ms int64) string {
	d := now.Sub(time.UnixMilli(ms))
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	default:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
}

// whyText says why a name was blocked, in a few words after a separator ("" for the lists).
func whyText(why string) string {
	switch why {
	case filter.WhyScam:
		return " · scam site"
	case filter.WhyLearned:
		return " · added on this computer"
	case filter.WhyDisguise:
		return " · data collector in disguise"
	}
	return ""
}

// companyNamer names the company behind an address, for the block page; it reads the company map once.
func companyNamer() func(string) string {
	var ix *lookup.Index
	var tried bool
	return func(host string) string {
		if !tried {
			tried = true
			ix, _, _ = data.Index()
		}
		if ix == nil {
			return ""
		}
		if r := ix.Resolve(host); r.Company != nil {
			return r.Company.Name
		}
		return ""
	}
}

// blockPage is `privatize block page on | off | status`.
func (a *App) blockPage(sub string, quiet bool) int {
	if !useFilter() {
		fmt.Fprintln(a.Err, "The block page needs the Privatize filter, which runs on a Mac and on Linux.")
		return ExitInput
	}
	if appBlocking() {
		fmt.Fprintf(a.Err, "The Privatize app is blocking on %s, so privatize doesn't show a page.\n", thisComputerInText())
		return ExitInput
	}
	st, on := filter.Active()
	switch sub {
	case "", "status":
		switch {
		case on && st.Page && filter.PageActive():
			fmt.Fprintln(a.Out, "The block page is on: a blocked site you open shows a page saying so, with buttons to unblock it.")
		case on && st.Page:
			fmt.Fprintln(a.Out, "The block page is on, but it isn't answering right now; blocked sites just don't open. See "+filter.LogPath())
		default:
			fmt.Fprintln(a.Out, "The block page is off: a blocked site just doesn't open. Turn it on with: "+a.adminCommand("block page on"))
		}
		return ExitOK
	case "on":
		if !on {
			fmt.Fprintln(a.Err, "Turn blocking on first: "+a.adminCommand("block on"))
			return ExitInput
		}
		if os.Geteuid() != 0 {
			if code, ran := a.asAdmin(a.args); ran {
				return code
			}
			fmt.Fprintln(a.Err, "Turning the block page on needs an administrator. Run: "+a.adminCommand("block page on"))
			return ExitInput
		}
		if !quiet {
			fmt.Fprintln(a.Out, "To show a page on https sites, privatize makes a certificate that exists only on this computer, and")
			fmt.Fprintln(a.Out, "the system trusts it. It's only used for sites privatize is blocking, and its key never leaves this")
			fmt.Fprintln(a.Out, "computer. "+a.dim("Turn it off, and the certificate is deleted, with: "+a.adminCommand("block page off")))
			if runtime.GOOS == "darwin" {
				fmt.Fprintln(a.Out, a.dim("macOS may ask for your password to trust it."))
			}
			fmt.Fprintln(a.Out)
		}
		if err := filter.PageOn(); err != nil {
			fmt.Fprintln(a.Err, "The block page couldn't be turned on:", err)
			filter.PageOff()
			return ExitInput
		}
		fmt.Fprintln(a.Out, "The block page is on. Open a blocked site to see it.")
		if runtime.GOOS == "linux" {
			fmt.Fprintln(a.Out, a.dim("Firefox and Chrome need certutil (libnss3-tools) to trust it; without it, they show a certificate warning instead."))
		}
		return ExitOK
	case "off":
		if os.Geteuid() != 0 {
			if code, ran := a.asAdmin(a.args); ran {
				return code
			}
			fmt.Fprintln(a.Err, "Turning the block page off needs an administrator. Run: "+a.adminCommand("block page off"))
			return ExitInput
		}
		if err := filter.PageOff(); err != nil {
			fmt.Fprintln(a.Err, "The block page couldn't be turned off completely:", err)
			fmt.Fprintln(a.Err, "Run "+a.adminCommand("block page off")+" again.")
			return ExitInput
		}
		if !quiet {
			fmt.Fprintln(a.Out, "The block page is off, and its certificate is deleted. Blocked sites just don't open again.")
		}
		return ExitOK
	}
	return a.usageError("block", fmt.Sprintf("block page takes on, off or status, not %q", sub))
}

// settle waits, up to 3 seconds, until this computer's own lookups give the new answer: on Linux the system's
// resolver can keep giving an empty one for a second or two after the change, so "reload the page" would fail.
func settle(name string, blocked bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		addrs, err := net.DefaultResolver.LookupHost(ctx, name)
		if err == nil && len(addrs) > 0 {
			zero := addrs[0] == "0.0.0.0" || addrs[0] == "::" || addrs[0] == filter.PageAddr
			if zero == blocked {
				return
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(200 * time.Millisecond):
		}
	}
}
