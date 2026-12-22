//go:build windows

package cli

import (
	"os"
	"syscall"
)

// Windows consoles take colour codes and send arrow keys as the same codes a Mac or Linux terminal does, once asked
// to (Windows 10 and later). Without this, the menu would show stray characters on an older console window.
const (
	enableProcessedInput            = 0x0001
	enableLineInput                 = 0x0002
	enableEchoInput                 = 0x0004
	enableVirtualTerminalInput      = 0x0200
	enableVirtualTerminalProcessing = 0x0004
)

var setConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")

func getMode(f *os.File) (uint32, bool) {
	var m uint32
	return m, syscall.GetConsoleMode(syscall.Handle(f.Fd()), &m) == nil
}

func setMode(f *os.File, m uint32) bool {
	r, _, _ := setConsoleMode.Call(f.Fd(), uintptr(m))
	return r != 0
}

// consoleColors turns on colour codes for this console window; false if it can't take them.
func consoleColors() bool {
	m, ok := getMode(os.Stdout)
	return ok && (m&enableVirtualTerminalProcessing != 0 || setMode(os.Stdout, m|enableVirtualTerminalProcessing))
}

// rawKeys reads key presses one at a time, unshown, with Ctrl-C as a key, as the stty call does on a Mac.
func rawKeys() (func(), error) {
	saved, ok := getMode(os.Stdin)
	if !ok {
		return nil, errNoLive
	}
	raw := saved&^(enableLineInput|enableEchoInput|enableProcessedInput) | enableVirtualTerminalInput
	if !setMode(os.Stdin, raw) {
		return nil, errNoLive
	}
	return func() { setMode(os.Stdin, saved) }, nil
}
