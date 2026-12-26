//go:build windows

package main

import (
	"bufio"
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"github.com/theokayco/privatize/cli/internal/cli"
)

// waitIfOwnWindow keeps the window open when Windows made a console just for privatize, as when it's opened from the
// Start menu (the Microsoft Store edition has a Start entry), so the help doesn't flash and vanish. In a terminal the
// console is shared with the shell, and nothing changes.
func waitIfOwnWindow(args []string) {
	if len(args) > 0 {
		return
	}
	var ids [2]uint32
	n, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&ids[0])), 2)
	if n != 1 {
		return
	}
	fmt.Fprintf(os.Stderr, "\nPrivatize works in a terminal too: open Terminal in its folder and type %s\nPress Enter to close this window.", cli.Typed())
	bufio.NewReader(os.Stdin).ReadString('\n')
}
