//go:build !darwin && !linux

package cli

import (
	"context"
	"errors"
	"io"
)

const liveSupported = false

var errNoLive = errors.New("not supported here")

func rawTerminal() (func(), error)    { return nil, errNoLive }
func terminalSize() (int, int)        { return 80, 24 }
func sudoLogin(context.Context) error { return errNoLive }
func startCapture(string, ...string) (io.Reader, func(), func() string, error) {
	return nil, nil, nil, errNoLive
}
