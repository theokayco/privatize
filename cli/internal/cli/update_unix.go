//go:build !windows

package cli

import (
	"os"
	"syscall"
)

// sameOwner gives a file the owner another one has.
func sameOwner(path string, like os.FileInfo) {
	if st, ok := like.Sys().(*syscall.Stat_t); ok && os.Geteuid() == 0 {
		_ = os.Chown(path, int(st.Uid), int(st.Gid))
	}
}

// replaceExe puts the new program in the old one's place in one step; the running one keeps its file until it ends.
func replaceExe(tmp, exe string) error { return os.Rename(tmp, exe) }
