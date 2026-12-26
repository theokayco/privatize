//go:build !darwin && !linux

package cli

import (
	"context"
	"errors"
	"io"
	"os/exec"
)

const liveSupported = false

var errNoLive = errors.New("not supported here")

func rawTerminal() (func(), error)    { return nil, errNoLive }
func rawScreen() (func(), error)      { return nil, errNoLive }
func terminalSize() (int, int)        { return 80, 24 }
func sudoLogin(context.Context) error { return errNoLive }

func blockerCommand(string, string) (*exec.Cmd, error)     { return nil, errNoLive }
func elevatedCommand(string, ...string) (*exec.Cmd, error) { return nil, errNoLive }

// The menu reads keys a line at a time here, and a command that needs an administrator runs as privatize does.
func runElevated(context.Context, io.Writer, []string) (int, bool) { return 0, false }
func startCapture(string, ...string) (io.Reader, func(), func() string, error) {
	return nil, nil, nil, errNoLive
}
