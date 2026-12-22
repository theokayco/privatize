//go:build !darwin && !linux && !windows

package cli

func consoleColors() bool      { return true }
func rawKeys() (func(), error) { return nil, errNoLive }
