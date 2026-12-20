package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/api"
	"github.com/theokayco/privatize/cli/internal/config"
)

func (a *App) sync(args []string) int {
	f := a.newFlags("sync", "sync --pihole | --adguard [--out file] [--every 1h]",
		`Downloads the hourly scam feed (CLI Pro) and writes it as a list Pi-hole or AdGuard Home can read:
one name a line for Pi-hole, ||name^ rules for AdGuard Home. Then it prints how to add the file as a local
list and how to run sync every hour.

It writes only the file you name with --out (default: privatize-scam.txt or privatize-scam-adguard.txt in
this folder) and never needs root. To write into /etc/pihole, point --out there yourself.

--every keeps running and syncs again at that interval; for most setups an hourly cron job or timer is
simpler (sync prints one for you).

The feed includes lists licensed GPL-3.0 (HaGeZi), so the file it writes carries GPL-3.0.`,
		`  privatize sync --pihole
  sudo privatize sync --pihole --out /etc/pihole/privatize-scam.txt
  privatize sync --adguard --out /opt/AdGuardHome/data/privatize-scam.txt --every 1h`)
	pihole := f.Bool("pihole", false, "write a Pi-hole list (one name a line)")
	adguard := f.Bool("adguard", false, "write an AdGuard Home list (||name^ rules)")
	out := f.String("out", "", "file to write")
	every := f.Duration("every", 0, "keep running and sync again at this interval, like 1h (at least 15m)")
	quiet := f.Bool("quiet", false, "print only problems (for scheduled runs)")
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	if len(pos) > 0 {
		return a.usageError("sync", "sync takes no file names; use --out")
	}
	if *pihole == *adguard {
		return a.usageError("sync", "pick one: --pihole or --adguard")
	}
	if *every != 0 && *every < 15*time.Minute {
		return a.usageError("sync", "--every is at least 15m; the feed changes hourly")
	}
	kind := "pihole"
	if *adguard {
		kind = "adguard"
	}
	path := *out
	if path == "" {
		path = "privatize-scam.txt"
		if *adguard {
			path = "privatize-scam-adguard.txt"
		}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return a.fail("sync", err)
	}
	c, source := a.client()
	if source == "" {
		return needsKey(a, "The hourly scam feed")
	}
	first := true
	for {
		code := a.syncOnce(c, kind, abs, *quiet || !first)
		if *every == 0 {
			if code == ExitOK && !*quiet {
				a.syncHelp(kind, abs, *out != "")
			}
			return code
		}
		if first && code == ExitOK && !*quiet {
			fmt.Fprintf(a.Out, "Syncing every %s. Ctrl-C stops.\n", every.String())
		}
		first = false
		select {
		case <-a.ctx.Done():
			fmt.Fprintln(a.Out, "Stopped.")
			return ExitOK
		case <-time.After(*every):
		}
	}
}

func (a *App) syncOnce(c *api.Client, kind, path string, quiet bool) int {
	domains, version, err := c.Feed(a.ctx)
	if err != nil {
		if p, ok := err.(*api.Problem); ok && p.Code == "cli_pro_only" {
			fmt.Fprintln(a.Err, "The hourly scam feed comes with CLI Pro; an API key can't download it.")
			fmt.Fprintln(a.Err, "Get CLI Pro with `privatize upgrade`.")
			return ExitNeedsPro
		}
		return a.fail("sync", err)
	}
	body := feedFile(kind, domains, version, a.Now())
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(stripHeader(old), stripHeader(body)) {
		if !quiet {
			fmt.Fprintf(a.Out, "%s is already current (%s, feed %s).\n", path, n(len(domains), "name", "names"), version)
		}
		return ExitOK
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return a.fail("sync", err)
	}
	if err := config.WriteFileAtomic(path, body, 0o644); err != nil {
		if os.IsPermission(err) {
			fmt.Fprintf(a.Err, "No permission to write %s. Pick a folder you own with --out, or run with sudo if you meant a system folder.\n", path)
			return ExitInput
		}
		return a.fail("sync", err)
	}
	if !quiet {
		fmt.Fprintf(a.Out, "Wrote %s to %s (feed %s).\n", n(len(domains), "name", "names"), path, version)
	}
	return ExitOK
}

func feedFile(kind string, domains []string, version string, now time.Time) []byte {
	var b bytes.Buffer
	c := "#"
	if kind == "adguard" {
		c = "!"
		fmt.Fprintf(&b, "! Title: Privatize scam feed\n")
	} else {
		fmt.Fprintf(&b, "# Privatize scam feed for Pi-hole\n")
	}
	fmt.Fprintf(&b, "%s Updated: %s\n", c, now.UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "%s Version: %s\n", c, version)
	fmt.Fprintf(&b, "%s Names: %d\n", c, len(domains))
	fmt.Fprintf(&b, "%s Made by privatize sync (CLI Pro). %s\n", c, config.AppSite)
	fmt.Fprintf(&b, "%s License: GPL-3.0 (the feed includes HaGeZi's lists, GPL-3.0)\n", c)
	fmt.Fprintf(&b, "%s\n", c)
	for _, d := range domains {
		if kind == "adguard" {
			b.WriteString("||" + d + "^\n")
		} else {
			b.WriteString(d + "\n")
		}
	}
	return b.Bytes()
}

func stripHeader(b []byte) []byte {
	var out [][]byte
	for _, l := range bytes.Split(b, []byte("\n")) {
		if len(l) > 0 && (l[0] == '#' || l[0] == '!') {
			continue
		}
		out = append(out, l)
	}
	return bytes.Join(out, []byte("\n"))
}

func (a *App) syncHelp(kind, path string, outGiven bool) {
	w := a.Out
	fmt.Fprintln(w)
	if kind == "pihole" {
		fmt.Fprintln(w, a.bold("Add it to Pi-hole once"))
		fmt.Fprintf(w, "  Pi-hole admin → Lists (Adlists) → Address: file://%s → Add\n", toSlash(path))
		fmt.Fprintln(w, "  Then update gravity: pihole -g")
		if !outGiven {
			fmt.Fprintln(w, a.dim("  Pi-hole reads lists as its own user: a folder like /etc/pihole works well (--out /etc/pihole/privatize-scam.txt, with sudo)."))
		}
	} else {
		fmt.Fprintln(w, a.bold("Add it to AdGuard Home once"))
		fmt.Fprintln(w, "  AdGuard Home → Filters → DNS blocklists → Add blocklist → Add a custom list")
		fmt.Fprintf(w, "  URL or path: %s\n", path)
		fmt.Fprintln(w, a.dim("  Recent versions only read files in folders allowed under filtering.safe_fs_patterns in AdGuardHome.yaml."))
	}
	exe, err := os.Executable()
	if err != nil {
		exe = "privatize"
	}
	cmd := fmt.Sprintf("%s sync --%s --out %s --quiet", quoteArg(exe), kind, quoteArg(path))
	if kind == "pihole" {
		cmd += " && pihole -g >/dev/null"
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, a.bold("Run it every hour"))
	switch runtime.GOOS {
	case "windows":
		fmt.Fprintf(w, "  Task Scheduler (PowerShell):\n  schtasks /Create /SC HOURLY /TN \"Privatize sync\" /TR \"\\\"%s\\\" sync --%s --out \\\"%s\\\" --quiet\"\n", exe, kind, path)
	case "darwin":
		fmt.Fprintf(w, "  cron (crontab -e):\n  17 * * * * %s\n", cmd)
		fmt.Fprintln(w, "  launchd: a LaunchAgent with StartInterval 3600 running the same command works too.")
	default:
		fmt.Fprintf(w, "  cron (crontab -e):\n  17 * * * * %s\n", cmd)
		fmt.Fprintf(w, "  systemd (user timer):\n  systemd-run --user --unit privatize-sync --on-calendar=hourly %s sync --%s --out %s --quiet\n", quoteArg(exe), kind, quoteArg(path))
	}
	fmt.Fprintln(w, a.dim("  Each run needs your CLI Pro licence, saved by `privatize login`, for the user the job runs as."))
}

func toSlash(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

func quoteArg(s string) string {
	if strings.ContainsAny(s, " '\"$`\\") {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	return s
}
