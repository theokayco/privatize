// Package config holds the CLI's settings file and where things live on disk.
package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
		return strings.TrimRight(b, "/")
	}
	return DefaultAPIBase
}

// Config is config.json. It never holds anything someone looked up.
type Config struct {
	LicenseKey string `json:"license_key,omitempty"`
	Plan       string `json:"plan,omitempty"`
	SignedIn   bool   `json:"signed_in,omitempty"` // the key is this computer's own, made by `privatize login` in the browser
	SavedAt    string `json:"saved_at,omitempty"`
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
	var c Config
	p, err := Path()
	if err != nil {
		return c, err
	}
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
	c.SavedAt = time.Now().UTC().Format(time.RFC3339)
	b, _ := json.MarshalIndent(c, "", "  ")
	return WriteFileAtomic(p, append(b, '\n'), 0o600)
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
	return os.Chmod(path, mode)
}

func isWindows() bool { return os.PathSeparator == '\\' }

// Key is the key to send: PRIVATIZE_API_KEY first, then the saved key. Source names where it came from:
// "PRIVATIZE_API_KEY", "login" (signed in from the browser) or "licence" (a pasted or bought licence key).
func Key() (key, source string) {
	if k := strings.TrimSpace(os.Getenv("PRIVATIZE_API_KEY")); k != "" {
		return k, "PRIVATIZE_API_KEY"
	}
	c, err := Load()
	if err == nil && c.LicenseKey != "" {
		if c.SignedIn {
			return c.LicenseKey, "login"
		}
		return c.LicenseKey, "licence"
	}
	return "", ""
}
