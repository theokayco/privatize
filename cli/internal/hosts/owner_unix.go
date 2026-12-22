//go:build !windows

package hosts

import (
	"os"
	"syscall"
)

// keepOwner gives the new file the old one's owner and group (root:wheel on a Mac, root:root on Linux).
func keepOwner(name string, fi os.FileInfo) {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		_ = os.Chown(name, int(st.Uid), int(st.Gid))
	}
}
