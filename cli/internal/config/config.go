// Package config holds the CLI's settings file and where things live on disk.
package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Dir is the CLI's folder in the user config dir (PRIVATIZE_CONFIG_DIR overrides it).
func Dir() (string, error) {
	if d := os.Getenv("PRIVATIZE_CONFIG_DIR"); d != "" {
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "privatize"), nil
}

// APIBase is the API's base URL: PRIVATIZE_API_BASE or the default.
func APIBase() string {
	if b := strings.TrimSpace(os.Getenv("PRIVATIZE_API_BASE")); b != "" {
		// The key goes with every request: only over https, or plain http to this computer (tests, a local API).
		if u, err := url.Parse(b); err == nil && (u.Scheme == "https" ||
			u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")) {
			return strings.TrimRight(b, "/")
		}
	}
	return DefaultAPIBase
}

// Config is config.json. It never holds anything someone looked up.
type Config struct {
	LicenseKey string `json:"license_key,omitempty"`
	Plan       string `json:"plan,omitempty"`
	SignedIn   bool   `json:"signed_in,omitempty"` // the key is this computer's own, made by `privatize login` in the browser
	SavedAt    string `json:"saved_at,omitempty"`
	Welcomed   bool   `json:"welcomed,omitempty"` // the menu's first-run welcome was shown
}

// Path is config.json's path.
func Path() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "config.json"), nil
}

// Load reads config.json; a missing file is an empty config.
func Load() (Config, error) {
	p, err := Path()
	if err != nil {
		return Config{}, err
	}
	return loadFrom(p)
}

func loadFrom(p string) (Config, error) {
	var c Config
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, errors.New("the settings file " + p + " isn't valid JSON")
	}
	return c, nil
}

// Save writes config.json readable only by its owner (0600).
func Save(c Config) error {
	p, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	GiveToUser(filepath.Dir(p))
	c.SavedAt = time.Now().UTC().Format(time.RFC3339)
	b, _ := json.MarshalIndent(c, "", "  ")
	return WriteFileAtomic(p, append(b, '\n'), 0o600)
}

// GiveToUser makes a file or folder in the user's home theirs when privatize runs under sudo (macOS's sudo keeps
// HOME), so a later run without sudo can still read and change it.
func GiveToUser(path string) {
	if runtime.GOOS == "windows" || os.Geteuid() != 0 {
		return
	}
	uid, err1 := strconv.Atoi(os.Getenv("SUDO_UID"))
	gid, err2 := strconv.Atoi(os.Getenv("SUDO_GID"))
	home := os.Getenv("HOME")
	if err1 != nil || err2 != nil || uid == 0 || home == "" || home == "/" || home == "/root" || home == "/var/root" {
		return
	}
	if abs, err := filepath.Abs(path); err != nil || !strings.HasPrefix(abs, filepath.Clean(home)+string(filepath.Separator)) {
		return
	}
	os.Lchown(path, uid, gid)
}

// WriteFileAtomic writes to a temporary file next to path and renames it into place.
func WriteFileAtomic(path string, b []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(mode); err != nil && !isWindows() {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	if err := os.Chmod(path, mode); err != nil {
		return err
	}
	GiveToUser(filepath.Dir(path))
	GiveToUser(path)
	return nil
}

func isWindows() bool { return os.PathSeparator == '\\' }

// Key is the key to send: PRIVATIZE_API_KEY first, then the saved key. Source names where it came from:
// "PRIVATIZE_API_KEY", "login" (signed in from the browser) or "licence" (a pasted or bought licence key).
func Key() (key, source string) {
	if k := strings.TrimSpace(os.Getenv("PRIVATIZE_API_KEY")); k != "" {
		return k, "PRIVATIZE_API_KEY"
	}
	c, err := Load()
	if (err != nil || c.LicenseKey == "") && sudoDir() != "" {
		c, err = loadFrom(filepath.Join(sudoDir(), "config.json"))
	}
	if err == nil && c.LicenseKey != "" {
		if c.SignedIn {
			return c.LicenseKey, "login"
		}
		return c.LicenseKey, "licence"
	}
	return "", ""
}

// KeyDir is the settings folder the saved licence was read from ("" when it comes from PRIVATIZE_API_KEY or there's
// none), so a scheduled job can be pointed at it.
func KeyDir() string {
	if strings.TrimSpace(os.Getenv("PRIVATIZE_API_KEY")) != "" {
		return ""
	}
	if c, err := Load(); err == nil && c.LicenseKey != "" {
		d, _ := Dir()
		return d
	}
	if d := sudoDir(); d != "" {
		if c, err := loadFrom(filepath.Join(d, "config.json")); err == nil && c.LicenseKey != "" {
			return d
		}
	}
	return ""
}

// sudoDir is the settings folder of the person who ran sudo, so `sudo privatize block on` finds their CLI Pro
// licence even where sudo gives root its own home folder (Linux). It's only read, never written.
// SudoUserDir is, when running under sudo, the settings folder of the user who ran sudo ("" otherwise).
func SudoUserDir() string { return sudoDir() }

func sudoDir() string {
	if runtime.GOOS == "windows" || os.Getenv("PRIVATIZE_CONFIG_DIR") != "" || os.Geteuid() != 0 {
		return ""
	}
	name := os.Getenv("SUDO_USER")
	if name == "" || name == "root" {
		return ""
	}
	home := ""
	if u, err := user.Lookup(name); err == nil {
		home = u.HomeDir
	} else if runtime.GOOS == "darwin" && !strings.ContainsAny(name, "/.") {
		home = "/Users/" + name // without cgo, Go can't ask macOS's directory service
	}
	if home == "" {
		return ""
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "privatize")
	}
	return filepath.Join(home, ".config", "privatize")
}
