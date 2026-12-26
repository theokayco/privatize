package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/logs"
)

// filterSource feeds live from the Privatize filter: every lookup on this computer, with whether the filter blocked
// it. It needs no password (the filter lets the people who can use sudo watch), and nothing runs as administrator.
// The filter also does live's blocking: data collectors that get through are sent to it, and it says when it added
// one.
func (a *App) filterSource(ctx context.Context) (*liveSource, error) {
	s, _, err := a.filterEvents(ctx)
	return s, err
}

func (a *App) filterEvents(ctx context.Context) (*liveSource, *filter.Conn, error) {
	c, err := filter.Dial()
	if err != nil {
		if !errors.Is(err, os.ErrPermission) && !strings.Contains(err.Error(), "permission denied") {
			return nil, nil, err
		}
		// Only the people who can use sudo may watch every lookup; this account isn't in that group, so sudo asks.
		if c, err = a.filterViaSudo(ctx, "watch"); err != nil {
			return nil, nil, err
		}
	}
	b := &liveBlocker{added: make(chan string, 256), done: make(chan struct{}), in: filterWriter{c}, wait: func() {}}
	a.blocker = b
	return a.follow(ctx, c, b), c, nil
}

// follow turns a connection to the filter or the counter into live's events, starting from today's counts. b hears what
// the filter added to the block; the counter has none.
func (a *App) follow(ctx context.Context, c *filter.Conn, b *liveBlocker) *liveSource {
	s := &liveSource{label: thisComputer(), idle: "Listening. Open an app or a website.", events: make(chan logs.Event, 1024),
		failed: make(chan error, 1), stop: func() { c.Close() }, today: make(chan counted, 1)}
	today := func(raw json.RawMessage) {
		var t counted
		if json.Unmarshal(raw, &t) == nil && t.Day != "" {
			select {
			case s.today <- t:
			default:
			}
		}
	}
	if raw, err := c.Today(1500 * time.Millisecond); err == nil {
		today(raw)
	}
	go func() {
		if b != nil {
			defer close(b.done)
		}
		for e := range c.Events {
			if strings.HasSuffix(e.Name, filter.CheckSuffix) {
				continue
			}
			at := time.UnixMilli(e.Time)
			var out []logs.Event
			switch e.Kind {
			case "day":
				c.AskToday()
				continue
			case "today":
				today(e.Today)
				continue
			case "added":
				if b == nil {
					continue
				}
				select {
				case b.added <- e.Name:
				case <-ctx.Done():
					return
				}
				continue
			case "q":
				out = append(out, logs.Event{Time: at, Host: e.Name, Type: e.Type, Blocked: e.Blocked})
				if len(e.Aliases) > 0 {
					out = append(out, logs.Event{Time: at, Host: e.Name, Aliases: e.Aliases})
				}
			}
			for _, le := range out {
				select {
				case s.events <- le:
				case <-ctx.Done():
					return
				}
			}
		}
		select {
		case s.failed <- errors.New("the Privatize " + map[bool]string{true: "filter", false: "counter"}[b != nil] + " stopped answering"):
		default:
		}
	}()
	return s
}

// filterViaSudo reads the filter through `sudo privatize filter watch`, after asking for the password.
func (a *App) filterViaSudo(ctx context.Context, what string) (*filter.Conn, error) {
	if os.Geteuid() != 0 {
		fmt.Fprintf(a.Out, "%s\n\n", a.bold("See the companies "+thisComputerInText()+" tries to reach, live."))
		fmt.Fprintln(a.Out, "Watching address lookups needs your password, since only people who can use sudo may.\nNothing is sent anywhere.")
		fmt.Fprintln(a.Out)
		if err := sudoLogin(ctx); err != nil {
			return nil, errNoPassword
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd, err := elevatedCommand(exe, "filter", what)
	if err != nil {
		return nil, err
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return filter.NewConn(out, in, func() error {
		in.Close()
		if cmd.Process != nil {
			cmd.Process.Kill()
		}
		return cmd.Wait()
	}), nil
}

// filterWriter hands live's "address per line" to the filter.
type filterWriter struct{ c *filter.Conn }

func (w filterWriter) Write(p []byte) (int, error) {
	if names := strings.Fields(string(p)); len(names) > 0 {
		if err := w.c.Add(names); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (w filterWriter) Close() error { return nil }

// errNoPassword: sudo wasn't given the password, so live stops there rather than asking again for tcpdump.
var errNoPassword = errors.New("it can't watch lookups without an administrator's password. `privatize live --demo` shows how it looks")

// filterBlocking is blockingNow for the filter: on, and how many entries it blocks.
func filterBlocking() (on bool, entries int, ok bool) {
	if _, active := filter.Active(); !active {
		return false, 0, false
	}
	if s, got := filter.LoadStatus(); got {
		return true, s.Rules, true
	}
	return true, 0, true
}
