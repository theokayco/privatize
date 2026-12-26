package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/config"
	"github.com/theokayco/privatize/cli/internal/filter"
)

// update is `privatize update`. It looks for a new version only when it's run: privatize never checks by itself,
// since that would be a request nobody asked for.
func (a *App) update(args []string) int {
	f := a.newFlags("update", "update [--check] [--json]",
		`Gets the newest version of privatize from its releases on GitHub (`+config.RepoURL+`/releases).

It downloads the release for this computer, checks it against the release's checksums (and the release's signature,
when cosign is installed), tries it, and only then puts it in this one's place. If anything doesn't check out,
nothing is changed. A copy from Homebrew is updated through Homebrew.

privatize never looks for updates by itself. The only thing GitHub sees is that a download was asked for.`,
		`  privatize update
  privatize update --check`).withJSON()
	check := f.Bool("check", false, "only say whether there's a newer version")
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	if len(pos) > 0 {
		return a.usageError("update", "it takes no version; it gets the newest one")
	}
	if *f.json && !*check {
		return a.usageError("update", "--json goes with --check")
	}
	latest, err := a.latestVersion()
	if err != nil {
		fmt.Fprintln(a.Err, "Couldn't look for a new version:", err)
		return ExitNetwork
	}
	newer := newerVersion(latest, Version)
	if *f.json {
		return a.writeJSON(map[string]any{"version": Version, "latest": latest, "update_available": newer})
	}
	if !newer {
		fmt.Fprintf(a.Out, "You have the newest version (%s).\n", Version)
		return ExitOK
	}
	notes := config.RepoURL + "/releases/tag/v" + latest
	if *check {
		fmt.Fprintf(a.Out, "Privatize %s is out; you have %s. Get it with: privatize update\n", latest, Version)
		fmt.Fprintln(a.Out, a.dim("What's new: "+notes))
		return ExitOK
	}
	exe, err := a.updatePath()
	if err != nil {
		return a.fail("update", err)
	}
	switch {
	case strings.Contains(Version, "dev"):
		fmt.Fprintf(a.Out, "Privatize %s is out. This copy was built from the source, so build it again, or run:\n", latest)
		fmt.Fprintln(a.Out, "  go install github.com/theokayco/privatize/cli/cmd/privatize@latest")
		return ExitOK
	case strings.Contains(filepath.ToSlash(exe), "/Cellar/"):
		if code := a.brewUpgrade(latest); code != ExitOK {
			return code
		}
		return a.updateFilter("")
	}

	dir := filepath.Dir(exe)
	fmt.Fprintf(a.Out, "Updating privatize %s → %s\n", Version, a.bold(latest))
	tmp, err := os.CreateTemp(dir, ".privatize-update-*"+filepath.Ext(exe))
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			if code, ran := a.asAdmin(a.args); ran {
				return code
			}
			fmt.Fprintf(a.Err, "privatize is in %s, which needs an administrator to change. Run: %s\n", dir, a.adminCommand("update"))
			return ExitInput
		}
		return a.fail("update", err)
	}
	defer os.Remove(tmp.Name())
	bin, how, err := a.downloadRelease(latest)
	if err != nil {
		tmp.Close()
		fmt.Fprintln(a.Err, "Nothing was changed:", err)
		var bad badDownload
		if errors.As(err, &bad) {
			return ExitInput
		}
		return ExitNetwork
	}
	fmt.Fprintf(a.Out, "  %s %s\n", a.green("✓"), how)
	_, err = tmp.Write(bin)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o755)
	}
	if err != nil {
		return a.fail("update", err)
	}
	if err := a.tryBinary(tmp.Name(), latest); err != nil {
		fmt.Fprintln(a.Err, "The new version doesn't run here, so nothing was changed:", err)
		return ExitInput
	}
	if fi, err := os.Stat(exe); err == nil {
		sameOwner(tmp.Name(), fi) // run with sudo, a copy in someone's home folder stays theirs
	}
	if err := replaceExe(tmp.Name(), exe); err != nil {
		return a.fail("update", err)
	}
	fmt.Fprintf(a.Out, "  %s Privatize %s is installed\n", a.green("✓"), latest)
	fmt.Fprintln(a.Out, a.dim("  What's new: "+notes))
	return a.updateFilter(exe)
}

func (a *App) updatePath() (string, error) {
	exe := a.Exe
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return "", err
		}
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	return exe, nil
}

// updateFilter brings the running filter to the new version: it's a copy of privatize of its own.
func (a *App) updateFilter(exe string) int {
	if a.Exe == "" && filter.CounterInstalled() { // the counter too
		if exe == "" || !a.interactive() {
			fmt.Fprintln(a.Out, "The counter still runs the old version. Bring it up to date with: "+a.adminCommand("count on"))
		} else {
			fmt.Fprintln(a.Out, "\nThe counter runs a copy of its own, so that's next.")
			if _, ran := runElevated(a.ctx, a.Out, []string{"count", "on", "--quiet"}); !ran {
				c := exec.CommandContext(a.ctx, exe, "count", "on", "--quiet")
				c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
				c.Run()
			}
		}
	}
	if a.Exe != "" || !useFilter() || appBlocking() {
		return ExitOK
	}
	if _, on := filter.Active(); !on {
		return ExitOK
	}
	if exe == "" || !a.interactive() {
		fmt.Fprintln(a.Out, "Blocking still runs the old version. Bring it up to date with: "+a.adminCommand("block update"))
		return ExitOK
	}
	fmt.Fprintln(a.Out, "\nBlocking runs a copy of its own, so that's next.")
	if code, ran := runElevated(a.ctx, a.Out, []string{"block", "update"}); ran {
		return code
	}
	c := exec.CommandContext(a.ctx, exe, "block", "update") // already an administrator: the new file, not this process
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return ExitInput
	}
	return ExitOK
}

func (a *App) brewUpgrade(latest string) int {
	const formula = "theokayco/tap/privatize"
	brew, err := exec.LookPath("brew")
	if err != nil || os.Getuid() == 0 || !a.interactive() {
		fmt.Fprintf(a.Out, "Privatize %s is out. This copy came from Homebrew, so update it with: brew upgrade %s\n", latest, formula)
		return ExitOK
	}
	fmt.Fprintf(a.Out, "This copy came from Homebrew. Running: brew upgrade %s\n", formula)
	c := exec.CommandContext(a.ctx, brew, "upgrade", formula)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		fmt.Fprintln(a.Err, "Homebrew couldn't update it:", err)
		return ExitInput
	}
	return ExitOK
}

// ---------------------------------------------------------------------------------------------------------------
// The download

// badDownload: what came isn't the release, so it isn't used.
type badDownload string

func (b badDownload) Error() string { return string(b) }

var versionShape = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

func (a *App) releases() string {
	if a.Releases != "" {
		return a.Releases
	}
	return config.RepoURL + "/releases"
}

// updateClient follows redirects only to https (GitHub keeps release files on another host of its own).
func (a *App) updateClient() *http.Client {
	return &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		if r.URL.Scheme != "https" && a.Releases == "" {
			return errors.New("sent to an address that isn't https")
		}
		return nil
	}}
}

// latestVersion reads where GitHub's "latest release" address leads, as the installer does.
func (a *App) latestVersion() (string, error) {
	c := a.updateClient()
	c.Timeout = 20 * time.Second
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(a.ctx, http.MethodHead, a.releases()+"/latest", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "privatize-cli")
	r, err := c.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return "", err
	}
	r.Body.Close()
	loc := r.Header.Get("Location")
	v := strings.TrimPrefix(loc[strings.LastIndexByte(loc, '/')+1:], "v")
	if !versionShape.MatchString(v) {
		return "", fmt.Errorf("GitHub didn't name a release (%s)", r.Status)
	}
	return v, nil
}

func (a *App) get(address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(a.ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "privatize-cli")
	r, err := a.updateClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", address[strings.LastIndexByte(address, '/')+1:], r.Status)
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = badDownload("the download is larger than a release can be")
	}
	return b, err
}

// downloadRelease gets the program for this computer out of a release, once it matches the release's checksums.
func (a *App) downloadRelease(version string) (bin []byte, how string, err error) {
	ext, name := ".tar.gz", "privatize"
	if runtime.GOOS == "windows" {
		ext, name = ".zip", "privatize.exe"
	}
	archive := fmt.Sprintf("privatize_%s_%s_%s%s", version, runtime.GOOS, runtime.GOARCH, ext)
	base := a.releases() + "/download/v" + version + "/"
	sums, err := a.get(base+"checksums.txt", 1<<20)
	if err != nil {
		return nil, "", err
	}
	want := ""
	for _, l := range strings.Split(string(sums), "\n") {
		if p := strings.Fields(l); len(p) == 2 && strings.TrimPrefix(p[1], "*") == archive {
			want = strings.ToLower(p[0])
		}
	}
	if len(want) != 64 {
		return nil, "", badDownload(archive + " isn't in the release's checksums")
	}
	how = "The download matches the release's checksum"
	if cosign, err := exec.LookPath("cosign"); err == nil && a.Releases == "" {
		bundle, err := a.get(base+"checksums.txt.sigstore.json", 1<<20)
		if err != nil {
			return nil, "", err
		}
		if err := verifySignature(a.ctx, cosign, sums, bundle); err != nil {
			return nil, "", err
		}
		how = "The release is signed by theokayco/privatize, and the download matches it"
	}
	b, err := a.get(base+archive, 200<<20)
	if err != nil {
		return nil, "", err
	}
	if got := sha256.Sum256(b); hex.EncodeToString(got[:]) != want {
		return nil, "", badDownload("the download doesn't match the release's checksum")
	}
	bin, err = unpack(b, ext, name)
	if err != nil {
		return nil, "", badDownload("the download couldn't be unpacked: " + err.Error())
	}
	return bin, how, nil
}

func verifySignature(ctx context.Context, cosign string, sums, bundle []byte) error {
	dir, err := os.MkdirTemp("", "privatize-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	s, b := filepath.Join(dir, "checksums.txt"), filepath.Join(dir, "checksums.txt.sigstore.json")
	if err := errors.Join(os.WriteFile(s, sums, 0o600), os.WriteFile(b, bundle, 0o600)); err != nil {
		return err
	}
	err = exec.CommandContext(ctx, cosign, "verify-blob", "--bundle", b,
		"--certificate-identity-regexp", "^https://github.com/theokayco/privatize/",
		"--certificate-oidc-issuer", "https://token.actions.githubusercontent.com", s).Run()
	if err != nil {
		return badDownload("the release's signature doesn't check out")
	}
	return nil
}

// unpack takes the one file named name out of an archive.
func unpack(b []byte, ext, name string) ([]byte, error) {
	const limit = 300 << 20
	read := func(r io.Reader) ([]byte, error) {
		out, err := io.ReadAll(io.LimitReader(r, limit+1))
		if err == nil && len(out) > limit {
			err = errors.New("too large")
		}
		return out, err
	}
	if ext == ".zip" {
		z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return nil, err
		}
		for _, f := range z.File {
			if f.Name == name {
				r, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer r.Close()
				return read(r)
			}
		}
		return nil, errors.New(name + " isn't in it")
	}
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	t := tar.NewReader(gz)
	for {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			return nil, errors.New(name + " isn't in it")
		}
		if err != nil {
			return nil, err
		}
		if h.Name == name && h.Typeflag == tar.TypeReg {
			return read(t)
		}
	}
}

// tryBinary runs the new program once, and checks that it says it's the version asked for.
func (a *App) tryBinary(path, version string) error {
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version", "--json").Output()
	if err != nil {
		return err
	}
	var v struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(out, &v) != nil || v.Version != version {
		return fmt.Errorf("it says it's version %q", v.Version)
	}
	return nil
}

// newerVersion says whether version a comes after b. A build from source ("0.1.0-dev") is older than any release.
func newerVersion(a, b string) bool {
	pa, pb := versionParts(a), versionParts(b)
	for i := range pa {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return strings.Contains(b, "-") && !strings.Contains(a, "-")
}

func versionParts(v string) (out [3]int) {
	v, _, _ = strings.Cut(strings.TrimPrefix(v, "v"), "-")
	for i, p := range strings.SplitN(v, ".", 3) {
		out[i], _ = strconv.Atoi(p)
	}
	return
}
