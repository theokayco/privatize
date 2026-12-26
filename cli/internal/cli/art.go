package cli

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// The menu's artwork is a small font of our own (tools/art). Apple's Terminal shows the private characters of any font
// the person has, so with it in their Fonts folder the menu has smooth letters and icons; anywhere else it's drawn in
// dots.

//go:embed art.ttf
var artFont []byte

const artFile = "Privatize Art.ttf"

// artReady puts the font in place when it isn't there and says whether this terminal shows it.
func (a *App) artReady() bool {
	if runtime.GOOS != "darwin" || os.Getenv("TERM_PROGRAM") != "Apple_Terminal" || os.Getenv("PRIVATIZE_NO_ART") != "" ||
		os.Getenv("SSH_CONNECTION") != "" || os.Getenv("TMUX") != "" || os.Geteuid() == 0 {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	fresh, err := putArt(filepath.Join(home, "Library", "Fonts"))
	if fresh {
		// Seen on the normal screen, after the menu. The Mac needs a moment to notice a new font.
		fmt.Fprintf(a.Out, "Added a small font for the menu's artwork: ~/Library/Fonts/%s\n", artFile)
		time.Sleep(time.Second)
	}
	return err == nil
}

func putArt(dir string) (fresh bool, err error) {
	path := filepath.Join(dir, artFile)
	if b, err := os.ReadFile(path); err == nil && bytes.Equal(b, artFont) {
		return false, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(dir, ".privatize-art-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(artFont)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	return err == nil, err
}
