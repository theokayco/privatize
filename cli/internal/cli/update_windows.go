package cli

import "os"

func sameOwner(string, os.FileInfo) {}

// replaceExe moves the running program aside, since Windows doesn't let it be overwritten, and puts the new one in
// its place. The old file goes with the next update.
func replaceExe(tmp, exe string) error {
	old := exe + ".old"
	_ = os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := os.Rename(tmp, exe); err != nil {
		_ = os.Rename(old, exe)
		return err
	}
	_ = os.Remove(old) // works only when nothing runs it
	return nil
}
