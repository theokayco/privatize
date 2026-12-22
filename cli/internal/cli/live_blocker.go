package cli

import (
	"bufio"
	"context"
	"io"
	"os"
	"strings"
	"time"
)

// liveBlocker adds addresses to the block while live runs. It's one `privatize block add --stdin`, run as
// administrator when live starts (sudo has just been given the password for tcpdump, so it doesn't ask again):
// live writes an address a line, and it answers with each one it added.
type liveBlocker struct {
	in     io.WriteCloser
	added  chan string
	done   chan struct{}
	wait   func()
	failed bool
}

// startLiveBlocker starts the blocker, once. When it can't, sendToBlocker says what to do instead.
func (a *App) startLiveBlocker(ctx context.Context) {
	if a.blocker != nil {
		return
	}
	b := &liveBlocker{added: make(chan string, 256), done: make(chan struct{})}
	a.blocker = b
	exe, err := os.Executable()
	if err != nil {
		b.failed = true
		return
	}
	c, err := blockerCommand(exe, a.HostsFile)
	if err != nil {
		b.failed = true
		return
	}
	in, err := c.StdinPipe()
	if err != nil {
		b.failed = true
		return
	}
	out, err := c.StdoutPipe()
	if err != nil {
		b.failed = true
		return
	}
	if err := c.Start(); err != nil {
		b.failed = true
		return
	}
	b.in = in
	b.wait = func() { _ = c.Wait() }
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			if h := strings.TrimSpace(sc.Text()); h != "" {
				select {
				case b.added <- h:
				case <-ctx.Done():
				}
			}
		}
		close(b.done)
	}()
}

// sendToBlocker hands names to the blocker, starting it if blocking was turned on after live started. It returns
// a note for the screen when it can't block them.
func (a *App) sendToBlocker(ctx context.Context, names []string) string {
	a.startLiveBlocker(ctx)
	b := a.blocker
	if !b.failed {
		select {
		case <-b.done: // sudo said no (the password timed out), or it stopped
			b.failed = true
		default:
		}
	}
	if !b.failed {
		if _, err := io.WriteString(b.in, strings.Join(names, "\n")+"\n"); err != nil {
			b.failed = true
		}
	}
	if b.failed {
		return "Couldn't block new ones here: " + a.adminCommand("block add "+names[0])
	}
	return ""
}

// blockerAdded delivers the names the blocker added; nil (which never delivers) when there's no blocker.
func (a *App) blockerAdded() <-chan string {
	if a.blocker == nil || a.blocker.failed {
		return nil
	}
	return a.blocker.added
}

// stopLiveBlocker lets the blocker finish what it was given, and waits a little for it.
func (a *App) stopLiveBlocker() {
	b := a.blocker
	a.blocker = nil // the next live (from the menu, say) starts its own
	if b == nil || b.in == nil {
		return
	}
	b.in.Close()
	finished := make(chan struct{})
	go func() { b.wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
	}
}
