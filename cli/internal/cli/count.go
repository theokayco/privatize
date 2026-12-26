package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/report"
)

const counterKeeps = `It counts tracking requests and changes nothing. It keeps your totals and the names of data collectors, never the
sites you visit, and nothing is sent anywhere.`

// count is `privatize count on | off | status`: the counter that runs in the background.
func (a *App) count(args []string) int {
	f := a.newFlags("count", "count [on | off | status] [--json]",
		`Keeps counting while privatize is closed, the way the Privatize app keeps running, so live and the menu carry on
from your real totals instead of starting at zero.

  on       start a small counter in the background (asks for your password once)
  off      stop it, and remove everything it kept
  status   today's numbers and the totals (the default)

`+counterKeeps+`

It runs tcpdump as administrator, told to watch address lookups (DNS, port 53) and nothing else, starts with the
computer, and uses very little power. With blocking on in privatize (privatize block on), the filter counts and
this one rests. Lookups that a browser or app encrypts itself can't be counted.`,
		`  privatize count on
  privatize count
  privatize count off`).withJSON()
	quiet := f.Bool("quiet", false, "print problems only")
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	sub := "status"
	if len(pos) > 0 {
		sub = pos[0]
	}
	if len(pos) > 1 || sub != "on" && sub != "off" && sub != "status" {
		return a.usageError("count", "pick one of on, off or status")
	}
	if sub == "status" {
		return a.countStatus(*f.json)
	}
	if err := counterSupported(); err != nil && sub == "on" {
		fmt.Fprintln(a.Err, "The counter can't run here:", err)
		return ExitInput
	}
	if sub == "off" && !filter.CounterInstalled() {
		fmt.Fprintln(a.Out, "The counter is already off.")
		return ExitOK
	}
	if os.Geteuid() != 0 {
		if code, ran := a.asAdmin(a.args); ran {
			return code
		}
		fmt.Fprintf(a.Err, "The counter runs as part of the system, so it needs an administrator. Run: sudo privatize count %s\n", sub)
		return ExitInput
	}
	if sub == "off" {
		if err := filter.RemoveCounter(); err != nil {
			return a.fail("count", err)
		}
		fmt.Fprintln(a.Out, "The counter is off, and what it kept is removed.")
		return ExitOK
	}
	exe, err := os.Executable()
	if err != nil {
		return a.fail("count", err)
	}
	if err := filter.InstallCounter(Version, exe); err != nil {
		fmt.Fprintln(a.Err, "The counter couldn't start, so nothing was left behind:", err)
		return ExitInput
	}
	if !*quiet {
		fmt.Fprintf(a.Out, "Counting from now on, on %s, also while privatize is closed.\n", thisComputerInText())
		fmt.Fprintln(a.Out, a.dim("Turn it off any time with: privatize count off"))
	}
	return ExitOK
}

func counterSupported() error {
	switch {
	case runtime.GOOS != "darwin" && runtime.GOOS != "linux":
		return errors.New("it needs macOS or Linux for now")
	case tcpdumpPath() == "":
		return errors.New("tcpdump isn't installed (for example `sudo apt install tcpdump`)")
	case runtime.GOOS == "linux":
		if _, err := os.Stat("/run/systemd/system"); err != nil {
			return errors.New("it needs systemd")
		}
	}
	return nil
}

func (a *App) countStatus(asJSON bool) int {
	s, ok := filter.CounterStatus(a.Now())
	by := "counter"
	if _, on := filter.Active(); on {
		s, ok = filter.LoadStatus()
		by = "filter"
	}
	if asJSON {
		return a.writeJSON(map[string]any{"on": ok, "installed": filter.CounterInstalled(), "by": by, "lookups_today": s.Lookups, "blocked_today": s.Blocked, "through_today": s.Through})
	}
	if !ok {
		if filter.CounterInstalled() {
			fmt.Fprintln(a.Out, "The counter is on, but it isn't answering right now. If it stays like this, run: privatize count on")
			return ExitOK
		}
		fmt.Fprintln(a.Out, "The counter is off, so numbers start at zero each time live opens. Keep them going with: privatize count on")
		return ExitOK
	}
	fmt.Fprintf(a.Out, "Counting on %s, also while privatize is closed.\n", thisComputerInText())
	fmt.Fprintf(a.Out, "Today: %s blocked, %s not blocked, of %s.\n", n(int(s.Blocked), "tracking request", "tracking requests"), report.Number(int(s.Through)), n(int(s.Lookups), "lookup", "lookups"))
	if by == "counter" && s.Version != Version {
		fmt.Fprintln(a.Out, "The counter is privatize "+s.Version+"; to run this one ("+Version+"), run: privatize count on")
	}
	return ExitOK
}

// keepCounting says whether the counter runs, offering it at a terminal when it doesn't.
func (a *App) keepCounting(ctx context.Context) bool {
	if _, ok := filter.CounterStatus(a.Now()); ok {
		return true
	}
	if a.noOffer || !a.InIsTTY || !a.OutIsTTY || a.HostsFile != "" || os.Geteuid() == 0 || counterSupported() != nil {
		return false
	}
	fmt.Fprintf(a.Out, "%s\n\n", a.bold("Keep counting while privatize is closed?"))
	fmt.Fprintf(a.Out, "A small counter can keep running on %s, the way the Privatize app does, so your totals and live carry on from where they were. %s\n", thisComputerInText(), strings.ReplaceAll(counterKeeps, "\n", " "))
	fmt.Fprintln(a.Out, a.dim("Turn it off any time with: privatize count off"))
	if !a.wantCount {
		if s := strings.ToLower(a.ask("Keep counting? (Enter for yes, n for just this once) ")); strings.HasPrefix(s, "n") || strings.HasPrefix(s, "q") {
			fmt.Fprintln(a.Out)
			a.noOffer = true // not again until privatize is opened anew
			return false
		}
	}
	fmt.Fprintln(a.Out)
	return a.startCounter(ctx)
}

func (a *App) startCounter(ctx context.Context) bool {
	elevate := a.Elevate
	if elevate == nil {
		elevate = func(args []string) (int, bool) { return runElevated(ctx, a.Out, args) }
	}
	code, ran := elevate([]string{"count", "on", "--quiet"})
	return ran && code == ExitOK
}

// counterSource feeds live from the counter: today's numbers first, then each lookup. No password.
func (a *App) counterSource(ctx context.Context) (*liveSource, error) {
	c, err := filter.DialCounter()
	if err != nil {
		if !errors.Is(err, os.ErrPermission) && !strings.Contains(err.Error(), "permission denied") {
			return nil, err
		}
		if c, err = a.filterViaSudo(ctx, "watch-count"); err != nil {
			return nil, err
		}
	}
	return a.follow(ctx, c, nil), nil
}

// runCounter is the counter, as the system runs it.
func (a *App) runCounter() int {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer cancel()
	ix, _, err := data.Index()
	if err != nil {
		return a.fail("count", err)
	}
	t := newTally(ix, time.Now)
	var blocks atomic.Pointer[func(string) bool]
	none := func(string) bool { return false }
	blocks.Store(&none)
	var checked time.Time
	names := 0
	err = filter.RunCounter(ctx, filter.CounterOptions{
		Version: Version, Tally: t, Log: a.Err,
		Load: t.Load,
		Blocking: func() int {
			if time.Since(checked) < 15*time.Second {
				return names
			}
			checked = time.Now()
			on, size := a.blockingNow()
			f := none
			switch {
			case on && a.appBlocks() && a.appRules != nil:
				rules := a.appRules
				f = func(h string) bool { b, _ := rules.Blocked(h); return b }
			case on:
				set := a.blockedSet()
				f = func(h string) bool { return set[h] }
			default:
				size = 0
			}
			blocks.Store(&f)
			names = size
			t.setBlocking(size)
			return size
		},
		Watch: func(ctx context.Context, see func(filter.Event)) error {
			out, stop, exited, err := startCapture(tcpdumpPath(), captureArgs()...)
			if err != nil {
				return err
			}
			defer stop()
			go func() { <-ctx.Done(); stop() }()
			sc := bufio.NewScanner(out)
			sc.Buffer(make([]byte, 64*1024), 1<<20)
			for sc.Scan() {
				now := time.Now()
				if e, ok := parseTcpdump(sc.Text(), now); ok {
					fe := filter.Event{Kind: "q", Time: now.UnixMilli(), Name: e.Host, Type: e.Type, Aliases: e.Aliases}
					fe.Blocked = len(e.Aliases) == 0 && (*blocks.Load())(e.Host)
					see(fe)
				}
			}
			if ctx.Err() != nil {
				return nil
			}
			return errors.New("tcpdump: " + exited())
		},
	})
	if err != nil {
		fmt.Fprintln(a.Err, err)
		return ExitInput
	}
	return ExitOK
}

// countFromMenu starts the counter for the menu, after w. It says so and waits when it couldn't.
func (a *App) countFromMenu() bool {
	a.noOffer, a.wantCount = false, true
	defer func() { a.wantCount = false }()
	fmt.Fprintln(a.Out)
	ok := false
	a.action(func() int {
		if ok = a.keepCounting(a.ctx); !ok {
			fmt.Fprintln(a.Out, "\n  Counting didn't start.")
			a.pause()
		}
		return ExitOK
	})
	return ok
}
