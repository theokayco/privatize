//go:build windows

package hosts

import "os"

func keepOwner(string, os.FileInfo) {}
