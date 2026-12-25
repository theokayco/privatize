package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/api"
	"github.com/theokayco/privatize/cli/internal/audit"
	"github.com/theokayco/privatize/cli/internal/config"
	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/logs"
	"github.com/theokayco/privatize/cli/internal/lookup"
	"github.com/theokayco/privatize/cli/internal/report"
	"github.com/theokayco/privatize/cli/internal/scan"
)

func (a *App) writeJSON(v any) int {
	enc := json.NewEncoder(a.Out)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return a.fail("json", err)
	}
	return ExitOK
}

func (a *App) index(cmd string) (*lookup.Index, data.Meta, int) {
	ix, m, err := data.Index()
	if err != nil {
		return nil, m, a.fail(cmd, err)
	}
	return ix, m, -1
}

func (a *App) dataLine(m data.Meta) string {
	return fmt.Sprintf("List %s (%s) · read offline, nothing was sent.", m.ListVersion, m.Origin)
}

// ---------------------------------------------------------------------------------------------------------------
// who

var kindWords = map[string]string{
	"data_collector": "data collector",
	"service":        "service, not a data collector",
	"protected":      "protected: never reported",
	"unlisted":       "not on our lists",
	"scam":           "on a scam list",
	"adult":          "on the adult-sites list",
	"gambling":       "on the gambling list",
}

func (a *App) who(args []string) int {
	f := a.newFlags("who", "who <address|link>... [--json]",
		`Names the company behind each address: who runs it, what kind of service it is, its risk, and whether it
collects data about people. Give hostnames or links; with none, reads them from standard input (one or more per
line). Works offline from the built-in company map and lists.`,
		`  privatize who graph.facebook.com
  privatize who https://ad.doubleclick.net/x api.stripe.com
  cat hosts.txt | privatize who --json`).withJSON()
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	if len(pos) == 0 {
		if a.InIsTTY {
			return a.usageError("who", "give one or more addresses, or pipe them in")
		}
		sc := bufio.NewScanner(a.In)
		sc.Buffer(make([]byte, 64*1024), 4<<20)
		for sc.Scan() {
			pos = append(pos, strings.Fields(sc.Text())...)
		}
		if err := sc.Err(); err != nil {
			fmt.Fprintln(a.Err, "Couldn't read all of standard input:", err)
			return ExitInput
		}
		if len(pos) == 0 {
			return a.usageError("who", "standard input held no addresses")
		}
	}
	ix, m, code := a.index("who")
	if code >= 0 {
		return code
	}
	results := make([]lookup.Result, 0, len(pos))
	for _, p := range pos {
		results = append(results, ix.Resolve(p))
	}
	if *f.json {
		return a.writeJSON(map[string]any{"object": "list", "count": len(results), "data": results,
			"list_version": ix.ListVersion, "updated_at": ix.UpdatedAt, "sources": ix.Sources})
	}
	if len(results) == 1 && a.OutIsTTY && results[0].Error == "" { // one address, asked by a person: say more
		a.whoCard(ix, results[0], m)
		return ExitOK
	}
	var rows [][]string
	for _, r := range results {
		if r.Error != "" {
			rows = append(rows, []string{truncate(r.Input, 40), "—", "—", "—", "not an address"})
			continue
		}
		name, label, risk := "—", "—", "—"
		if r.Company != nil {
			name = r.Company.Name
			if r.Company.Parent != nil && *r.Company.Parent != r.Company.Name {
				name += a.dim(" (" + *r.Company.Parent + ")")
			}
			label = r.Company.RoleLabel
			if rt := r.Company.RiskText(); rt != "" {
				risk = rt
			}
		}
		verdict := kindWords[r.Kind]
		if r.Kind == "data_collector" || r.Kind == "scam" {
			verdict = a.bold(verdict)
		}
		rows = append(rows, []string{truncate(r.Host, 40), name, label, risk, verdict})
	}
	a.table(a.Out, []string{"Address", "Company", "What it is", "Risk", "Verdict"}, rows)
	fmt.Fprintln(a.Out)
	fmt.Fprintln(a.Out, a.dim(a.dataLine(m)))
	return ExitOK
}

// ---------------------------------------------------------------------------------------------------------------
// scan and report

type scanFlags struct {
	since, format *string
	top           *int
	devices       listFlag
}

func addScanFlags(f *flagSet, topDefault int) *scanFlags {
	s := &scanFlags{}
	s.since = f.String("since", "", "only count lookups from this time on: 24h, 7d, 2w or a date like 2026-12-20")
	s.top = f.Int("top", topDefault, "show this many data collectors (0 for all)")
	s.format = f.String("format", "auto", "log format: auto, pihole, dnsmasq, adguard, bind, unbound, csv, plain, text")
	f.Var(&s.devices, "device", "only count this device's lookups (an address from the log; repeat or use commas)")
	return s
}

func (a *App) runScan(cmd string, sf *scanFlags, pos []string) (scan.Summary, data.Meta, int) {
	now := a.Now()
	since, err := logs.ParseSince(*sf.since, now)
	if err != nil {
		return scan.Summary{}, data.Meta{}, a.usageError(cmd, err.Error())
	}
	format, err := logs.ParseFormat(*sf.format)
	if err != nil {
		return scan.Summary{}, data.Meta{}, a.usageError(cmd, err.Error())
	}
	if len(pos) == 0 {
		if a.InIsTTY {
			return scan.Summary{}, data.Meta{}, a.usageError(cmd, "give one or more log files, or pipe a log in")
		}
		pos = []string{"-"}
	}
	var inputs []scan.Input
	var closeAll func()
	for _, p := range pos {
		if p == "-" {
			inputs = append(inputs, scan.Input{Name: "standard input", Reader: a.In})
		}
	}
	var files []string
	for _, p := range pos {
		if p != "-" {
			files = append(files, p)
		}
	}
	fileInputs, closeAll, err := scan.Files(files)
	if err != nil {
		return scan.Summary{}, data.Meta{}, a.fail(cmd, err)
	}
	defer closeAll()
	inputs = append(inputs, fileInputs...)
	ix, m, code := a.index(cmd)
	if code >= 0 {
		return scan.Summary{}, m, code
	}
	s := scan.New(ix, scan.Options{Since: since, Devices: sf.devices, Top: *sf.top, Format: format, Now: now})
	if err := s.ReadAll(inputs); err != nil {
		return scan.Summary{}, m, a.fail(cmd, err)
	}
	return s.Summary(), m, -1
}

func (a *App) scan(args []string) int {
	f := a.newFlags("scan", "scan <log>... [--since 24h] [--top 15] [--device 192.168.1.20] [--json]",
		`Reads DNS logs and names the companies your devices tried to reach: data collectors ranked by tracking
requests, what kind of service each is, its risk, the addresses used and which devices asked.

Reads Pi-hole (pihole.log), dnsmasq and router syslog, AdGuard Home (querylog.json), BIND query logs, Unbound
logs (log-queries: yes), Pi-hole CSV exports, plain lists of names, and any other text. Compressed .gz logs open
too. With no file, reads standard input.

Offline: the log is read on this computer and nothing is sent anywhere.`,
		`  privatize scan /var/log/pihole/pihole.log
  privatize scan querylog.json --since 24h --top 10
  ssh router logread | privatize scan --device 192.168.1.20
  privatize scan pihole.log --json > scan.json`).withJSON()
	sf := addScanFlags(f, 15)
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	sum, m, code := a.runScan("scan", sf, pos)
	if code >= 0 {
		return code
	}
	if *f.json {
		return a.writeJSON(sum)
	}
	a.printScan(sum, m, *sf.top)
	return ExitOK
}

func (a *App) printScan(s scan.Summary, m data.Meta, top int) {
	w := a.Out
	fmt.Fprintln(w, a.bold("The companies your devices contacted."))
	fmt.Fprintln(w)
	var files []string
	for _, f := range s.Files {
		files = append(files, filepath.Base(f.Path)+" ("+f.Label+")")
	}
	head := strings.Join(files, ", ")
	if span := report.Span(s); span != "" {
		head += " · " + span
	}
	if len(s.Devices) > 0 {
		head += fmt.Sprintf(" · %d %s", len(s.Devices), report.Plural(len(s.Devices), "device", "devices"))
	}
	fmt.Fprintln(w, a.dim(head))
	fmt.Fprintln(w)
	if s.Lookups == 0 {
		fmt.Fprintln(w, "No lookups found in this log. If it's in a format this CLI doesn't know, try --format text.")
		fmt.Fprintln(w)
		fmt.Fprintln(w, a.dim(a.dataLine(m)))
		return
	}
	fmt.Fprintf(w, "%s to %s\n", a.bold(report.Number(s.TrackingRequests)+" tracking "+report.Plural(s.TrackingRequests, "request", "requests")),
		a.bold(report.Number(s.DataCollectors)+" data "+report.Plural(s.DataCollectors, "collector", "collectors")))
	fmt.Fprintf(w, "That's %s of %s lookups.\n\n", report.Percent(s.Share), report.Number(s.Lookups))
	if len(s.Companies) > 0 {
		var rows [][]string
		for _, c := range s.Companies {
			risk := "—"
			if c.Risk != nil {
				risk = *c.Risk
			}
			var hosts []string
			for _, h := range c.TopHosts {
				hosts = append(hosts, h.Host)
			}
			dev := ""
			if len(s.Devices) > 0 {
				dev = report.Number(len(c.Devices))
			}
			rows = append(rows, []string{fmt.Sprint(c.Rank), truncate(c.Name, 24), c.RoleLabel, risk, report.Number(c.TrackingRequests),
				report.Percent(c.Share), dev, truncate(strings.Join(hosts, ", "), 56)})
		}
		headers := []string{"#", "Company", "What it is", "Risk", "Requests", "Share", "Devices", "Top addresses"}
		if len(s.Devices) == 0 {
			for i := range rows {
				rows[i] = append(rows[i][:6], rows[i][7])
			}
			headers = append(headers[:6], headers[7])
			a.table(w, headers, rows, 0, 4, 5)
		} else {
			a.table(w, headers, rows, 0, 4, 5, 6)
		}
		if top > 0 && s.DataCollectors > len(s.Companies) {
			fmt.Fprintln(w, a.dim(fmt.Sprintf("  Showing the top %d of %d. Use --top 0 for all.", len(s.Companies), s.DataCollectors)))
		}
		fmt.Fprintln(w)
	}
	if len(s.Devices) > 0 {
		fmt.Fprintln(w, a.bold("By device"))
		var rows [][]string
		for _, d := range s.Devices {
			var tops []string
			for _, c := range d.TopCompanies {
				tops = append(tops, fmt.Sprintf("%s (%s)", c.Name, report.Number(c.Count)))
			}
			rows = append(rows, []string{d.Device, report.Number(d.Lookups), report.Number(d.TrackingRequests), strings.Join(tops, ", ")})
		}
		a.table(w, []string{"Device", "Lookups", "Tracking requests", "Most often"}, rows, 1, 2)
		fmt.Fprintln(w)
	}
	if s.ScamRequests > 0 {
		var hs []string
		for _, h := range s.ScamHosts {
			hs = append(hs, fmt.Sprintf("%s (%d)", h.Host, h.Count))
		}
		fmt.Fprintf(w, "%s %s to addresses on scam lists: %s\nLists can be wrong; worth a look.\n\n", report.Number(s.ScamRequests),
			report.Plural(s.ScamRequests, "request", "requests"), strings.Join(hs, ", "))
	}
	fmt.Fprintln(w, a.dim(a.dataLine(m)))
}

func (a *App) report(args []string) int {
	f := a.newFlags("report", "report <log>... --html report.html | --csv report.csv [--since 24h] [--top 30]",
		`Reads DNS logs like scan and writes the result as a page you can open in any browser (one self-contained
HTML file: no outside fonts, scripts or images, nothing fetched) or as CSV for a spreadsheet. Give --html,
--csv or both.

Offline: the log is read on this computer and nothing is sent anywhere.`,
		`  privatize report pihole.log --html report.html
  privatize report querylog.json --since 7d --csv week.csv --html week.html`)
	htmlOut := f.String("html", "", "write an HTML report to this file")
	csvOut := f.String("csv", "", "write CSV to this file (- for standard output)")
	sf := addScanFlags(f, 30)
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	if *htmlOut == "" && *csvOut == "" {
		return a.usageError("report", "say where to write it: --html report.html or --csv report.csv")
	}
	sum, _, code := a.runScan("report", sf, pos)
	if code >= 0 {
		return code
	}
	if *htmlOut != "" {
		var b bytes.Buffer
		if err := report.HTML(&b, sum, report.Info{Version: Version, Generated: a.Now()}); err != nil {
			return a.fail("report", err)
		}
		if err := os.WriteFile(*htmlOut, b.Bytes(), 0o644); err != nil {
			return a.fail("report", err)
		}
		fmt.Fprintf(a.Out, "Wrote %s: %s tracking %s to %s data %s. It opens in any browser, offline.\n", *htmlOut,
			report.Number(sum.TrackingRequests), report.Plural(sum.TrackingRequests, "request", "requests"),
			report.Number(sum.DataCollectors), report.Plural(sum.DataCollectors, "collector", "collectors"))
	}
	if *csvOut != "" {
		var w io.Writer = a.Out
		var file *os.File
		if *csvOut != "-" {
			var err error
			if file, err = os.Create(*csvOut); err != nil {
				return a.fail("report", err)
			}
			w = file
		}
		err := report.CSV(w, sum)
		if file != nil {
			if cerr := file.Close(); err == nil {
				err = cerr
			}
		}
		if err != nil {
			return a.fail("report", err)
		}
		if file != nil {
			fmt.Fprintf(a.Out, "Wrote %s: %d %s.\n", *csvOut, len(sum.Companies), report.Plural(len(sum.Companies), "row", "rows"))
		}
	}
	return ExitOK
}

// ---------------------------------------------------------------------------------------------------------------
// audit

func (a *App) audit(args []string) int {
	f := a.newFlags("audit", "audit [folder] [--fail-on data_collectors|high] [--json]",
		`Finds tracking SDKs and data-collector addresses in an app or website project, and says what they usually
mean for Apple's App Privacy label and Google Play's Data safety form.

Reads package.json, package-lock.json, yarn.lock, pnpm-lock.yaml, Podfile, Podfile.lock, Package.resolved,
Package.swift, build.gradle(.kts), gradle/libs.versions.toml, requirements.txt, pyproject.toml, Pipfile and
pubspec.yaml, and addresses written in source and HTML (script src and other links). Skips node_modules, Pods,
build output and other folders that aren't your code. "May include" marks a general package (like firebase)
that only includes the SDK if you use that part.

Offline: nothing is sent anywhere. The hints are a starting point, not legal advice.

In CI, --fail-on data_collectors exits with 1 when any data collector is found.`,
		`  privatize audit
  privatize audit ./ios-app --json > audit.json
  privatize audit . --fail-on data_collectors`).withJSON()
	failOn := f.String("fail-on", "", "exit 1 when found: data_collectors (any data collector) or high (only high-risk ones)")
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	if *failOn != "" && *failOn != "data_collectors" && *failOn != "high" {
		return a.usageError("audit", "--fail-on takes data_collectors or high")
	}
	if len(pos) > 1 {
		return a.usageError("audit", "give one folder")
	}
	dir := "."
	if len(pos) == 1 {
		dir = pos[0]
	}
	ix, _, code := a.index("audit")
	if code >= 0 {
		return code
	}
	m, err := data.SDKs()
	if err != nil {
		return a.fail("audit", err)
	}
	rep, err := audit.Run(dir, ix, m)
	if err != nil {
		return a.fail("audit", err)
	}
	failing := auditFails(rep, *failOn)
	if *f.json {
		a.writeJSON(rep)
	} else {
		a.printAudit(rep)
	}
	if failing {
		if !*f.json {
			fmt.Fprintf(a.Err, "Failing because of --fail-on %s.\n", *failOn)
		}
		return ExitFound
	}
	return ExitOK
}

func auditFails(rep *audit.Report, on string) bool {
	if on == "" {
		return false
	}
	high := func(r *string) bool { return r != nil && *r == "high" }
	for _, s := range rep.SDKs {
		if s.Certainty == "found" && s.DataCollector && (on == "data_collectors" || high(s.Risk)) {
			return true
		}
	}
	for _, h := range rep.Hosts {
		if h.Kind == "scam" || (h.Kind == "data_collector" && (on == "data_collectors" || high(h.Risk))) {
			return true
		}
	}
	return false
}

func (a *App) printAudit(rep *audit.Report) {
	w := a.Out
	fmt.Fprintf(w, "%s\n%s\n\n", a.bold("Audit of "+rep.Dir), a.dim(fmt.Sprintf("%d dependency %s and %d source %s read",
		len(rep.FilesRead), report.Plural(len(rep.FilesRead), "file", "files"), rep.SourceFiles, report.Plural(rep.SourceFiles, "file", "files"))))
	if len(rep.SDKs) == 0 && len(rep.Hosts) == 0 {
		fmt.Fprintln(w, "No tracking SDKs or data-collector addresses found.")
		fmt.Fprintln(w, a.dim("List "+rep.ListVersion+" · read offline, nothing was sent."))
		return
	}
	var sure, maybe []audit.SDKFinding
	for _, s := range rep.SDKs {
		if s.Certainty == "found" {
			sure = append(sure, s)
		} else {
			maybe = append(maybe, s)
		}
	}
	printSDK := func(s audit.SDKFinding) {
		risk := ""
		if s.Risk != nil {
			risk = " · " + *s.Risk + " risk"
		}
		fmt.Fprintf(w, "  %s → %s · %s%s\n", a.bold(s.Name), s.Company, s.RoleLabel, risk)
		var where []string
		seen := map[string]bool{}
		for _, fi := range s.FoundIn {
			x := fi.File
			if fi.Package != "" && !strings.Contains(fi.Package, "/") || fi.Ecosystem == "cocoapods" {
				x += " (" + fi.Package + ")"
			}
			if !seen[x] {
				seen[x] = true
				where = append(where, x)
			}
		}
		if len(where) > 4 {
			where = append(where[:4], fmt.Sprintf("%d more", len(where)-4))
		}
		fmt.Fprintf(w, "      %s\n", a.dim("in "+strings.Join(where, ", ")))
		if h := s.Hints; h != nil {
			t := ""
			if h.AppleTracking {
				t = " · used to track"
			}
			fmt.Fprintf(w, "      Apple label: %s — %s%s\n", strings.Join(h.AppleTypes, ", "), strings.Join(h.ApplePurposes, ", "), t)
			sh := ""
			if h.GoogleShared {
				sh = " · shared"
			}
			fmt.Fprintf(w, "      Google Play: %s — %s%s\n", strings.Join(h.GoogleTypes, ", "), strings.Join(h.GooglePurposes, ", "), sh)
		}
	}
	if len(sure) > 0 {
		fmt.Fprintln(w, a.bold("Tracking SDKs"))
		for _, s := range sure {
			printSDK(s)
		}
		fmt.Fprintln(w)
	}
	if len(maybe) > 0 {
		fmt.Fprintln(w, a.bold("May include"))
		fmt.Fprintln(w, a.dim("  These packages include the SDK only if you use that part. Check your imports."))
		for _, s := range maybe {
			printSDK(s)
		}
		fmt.Fprintln(w)
	}
	if len(rep.Hosts) > 0 {
		fmt.Fprintln(w, a.bold("Data-collector addresses in source"))
		var rows [][]string
		for _, h := range rep.Hosts {
			risk := "—"
			if h.Risk != nil {
				risk = *h.Risk
			}
			where := strings.Join(h.Where, ", ")
			if h.Count > len(h.Where) {
				where += fmt.Sprintf(" and %d more", h.Count-len(h.Where))
			}
			rows = append(rows, []string{h.Host, h.Company, h.RoleLabel, risk, truncate(where, 60)})
		}
		a.table(w, []string{"Address", "Company", "What it is", "Risk", "Where"}, rows)
		fmt.Fprintln(w)
	}
	if len(rep.AppleLabel.DataTypes) > 0 {
		yes := func(b bool) string {
			if b {
				return "likely yes"
			}
			return "likely no"
		}
		fmt.Fprintln(w, a.bold("For Apple's App Privacy label"))
		fmt.Fprintf(w, "  Data types:     %s\n  Purposes:       %s\n  Used to track:  %s\n\n", strings.Join(rep.AppleLabel.DataTypes, ", "),
			strings.Join(rep.AppleLabel.Purposes, ", "), yes(rep.AppleLabel.Flag))
		fmt.Fprintln(w, a.bold("For Google Play's Data safety form"))
		fmt.Fprintf(w, "  Data types:     %s\n  Purposes:       %s\n  Shared:         %s\n\n", strings.Join(rep.GoogleDataSafety.DataTypes, ", "),
			strings.Join(rep.GoogleDataSafety.Purposes, ", "), yes(rep.GoogleDataSafety.Flag))
	}
	fmt.Fprintf(w, "%d data %s found.\n", rep.DataCollectors, report.Plural(rep.DataCollectors, "collector", "collectors"))
	fmt.Fprintln(w, a.dim(rep.Note))
	fmt.Fprintln(w, a.dim("List "+rep.ListVersion+" · read offline, nothing was sent."))
}

// ---------------------------------------------------------------------------------------------------------------
// version and update-data

func (a *App) version(args []string) int {
	f := a.newFlags("version", "version [--json]", "Shows the CLI's version and the version of the company map and lists it uses.", "").withJSON()
	if _, code := a.parse(f, args); code >= 0 {
		return code
	}
	m := data.Current()
	if *f.json {
		return a.writeJSON(map[string]any{"version": Version, "commit": Commit, "date": Date, "os": osLabel(),
			"list_version": m.ListVersion, "map_version": m.MapVersion, "updated_at": m.UpdatedAt, "data": m.Origin,
			"companies": m.Companies, "sdks": m.SDKs, "sources": m.Sources, "api_base": config.APIBase()})
	}
	build := ""
	if Commit != "" {
		build = " " + Commit
		if Date != "" {
			build += ", " + Date
		}
	}
	fmt.Fprintf(a.Out, "privatize %s (%s%s)\n", Version, osLabel(), build)
	names := 0
	for _, n := range m.ListSizes {
		names += n
	}
	updated := m.UpdatedAt
	if t, err := time.Parse(time.RFC3339, m.UpdatedAt); err == nil {
		updated = t.UTC().Format("2 Jan 2006 15:04 UTC")
	}
	fmt.Fprintf(a.Out, "Data: list %s, updated %s (%s)\n", m.ListVersion, updated, m.Origin)
	fmt.Fprintf(a.Out, "      %d companies, %d SDKs, %s names on lists\n", m.Companies, m.SDKs, report.Number(names))
	fmt.Fprintf(a.Out, "API:  %s\n", config.APIBase())
	if a.OutIsTTY {
		fmt.Fprintln(a.Out, a.dim("Get the newest version with: privatize update"))
	}
	return ExitOK
}

func (a *App) updateData(args []string) int {
	f := a.newFlags("update-data", "update-data [--json]",
		`Downloads the newest company map and lists (the offline snapshot) and keeps them in your settings folder.
From then on, every offline command uses whichever is newer: the copy built into this CLI or the download.
Nothing about you or your logs is sent; it's one plain download.

The API address comes from PRIVATIZE_API_BASE when set.`, `  privatize update-data`).withJSON()
	if _, code := a.parse(f, args); code >= 0 {
		return code
	}
	c, _ := a.client()
	c.Key = "" // the snapshot is free; no key needed
	gz, err := c.Snapshot(a.ctx)
	if err != nil {
		return a.fail("update-data", err)
	}
	s, err := data.ParseGzip(gz)
	if err != nil {
		fmt.Fprintf(a.Err, "The download didn't check out: %s. Nothing was changed.\n", err)
		return ExitNetwork
	}
	snapPath, metaPath, err := data.DownloadedPaths()
	if err != nil {
		return a.fail("update-data", err)
	}
	if err := os.MkdirAll(filepath.Dir(snapPath), 0o700); err != nil {
		return a.fail("update-data", err)
	}
	m := data.MetaOf(s)
	mb, _ := json.MarshalIndent(m, "", "  ")
	if err := config.WriteFileAtomic(snapPath, gz, 0o644); err != nil {
		return a.fail("update-data", err)
	}
	if err := config.WriteFileAtomic(metaPath, append(mb, '\n'), 0o644); err != nil {
		return a.fail("update-data", err)
	}
	emb := data.Embedded()
	using := "the download"
	m.Origin = "downloaded"
	if !data.Newer(m, emb) {
		using = "the built-in copy (it's as new or newer)"
	}
	if *f.json {
		return a.writeJSON(map[string]any{"downloaded": m, "built_in": emb, "using": data.Current().Origin, "path": snapPath})
	}
	fmt.Fprintf(a.Out, "Downloaded list %s (updated %s): %d companies.\n", m.ListVersion, m.UpdatedAt, m.Companies)
	fmt.Fprintf(a.Out, "Built in: list %s (updated %s).\n", emb.ListVersion, emb.UpdatedAt)
	fmt.Fprintf(a.Out, "Offline commands now use %s.\n", using)
	fmt.Fprintln(a.Out, a.dim("Saved to "+snapPath))
	return ExitOK
}

// ---------------------------------------------------------------------------------------------------------------
// company

func (a *App) company(args []string) int {
	f := a.newFlags("company", "company [id|name] [--offline] [--json]",
		`Shows what a company does, whether it collects data about people, what such services typically collect,
its addresses and its SDKs. With no name, it lists every company in the map.

With CLI Pro or PRIVATIZE_API_KEY it asks the API for the latest profile; otherwise (or with --offline) it
answers from the built-in company map.`,
		`  privatize company
  privatize company meta
  privatize company "Google Ads" --offline
  privatize company appsflyer --json`).withJSON()
	offline := f.Bool("offline", false, "answer from the built-in company map only")
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	query := strings.Join(pos, " ")
	ix, m, code := a.index("company")
	if code >= 0 {
		return code
	}
	if len(pos) == 0 {
		return a.companyList(ix, m, ix.Companies(), *f.json)
	}
	c := findCompany(ix, query)
	if c == nil {
		// Not its exact name: the one company it can only mean, or the few it could.
		if like := similarCompanies(ix, query); len(like) == 1 {
			c = like[0]
		} else if len(like) > 1 && !*f.json {
			fmt.Fprintf(a.Out, "%q could be:\n\n", query)
			return a.companyList(ix, m, like, false)
		}
	}
	id := query
	if c != nil {
		id = c.ID
	}
	sdkNames := sdksFor(id)
	c2, source := a.client()
	if !*offline && source != "" && (c != nil || companyID.MatchString(id)) { // the API knows ids like meta
		prof, err := c2.Company(a.ctx, id)
		if err == nil {
			if *f.json {
				return a.writeJSON(prof)
			}
			a.printProfileMap(prof, sdkNames, "from the API")
			return ExitOK
		}
		if c == nil {
			return a.fail("company", err)
		}
		// The company map here has the answer: give it, whatever the API said (offline, a lapsed plan, a limit).
		var ne *api.NetError
		if errors.As(err, &ne) {
			fmt.Fprintln(a.Err, a.dim("Couldn't reach the API; answering offline."))
		} else {
			fmt.Fprintln(a.Err, a.dim("Answering from the company map on this computer."))
		}
	}
	if c == nil {
		fmt.Fprintf(a.Err, "No company called %q in the company map (list %s).\n", query, m.ListVersion)
		if g := closestCompany(ix, query); g != nil {
			fmt.Fprintf(a.Err, "Did you mean %s? Run: privatize company %s\n", g.Name, g.ID)
		}
		fmt.Fprintln(a.Err, "See them all with `privatize company`, or find one by its address with `privatize who <address>`.")
		return ExitInput
	}
	p := ix.Profile(c)
	if len(p.SDKs) == 0 {
		p.SDKs = sdkNames
	}
	if *f.json {
		return a.writeJSON(map[string]any{"object": "company", "id": p.ID, "name": p.Name, "parent": p.Parent,
			"data_collector": p.DataCollector, "role": p.Role, "role_label": p.RoleLabel, "risk": p.Risk, "rated": p.Rated,
			"does": p.Does, "typically_collects": p.TypicallyCollects, "domains": p.Domains, "sdks": p.SDKs,
			"list_version": ix.ListVersion, "updated_at": ix.UpdatedAt, "sources": ix.Sources, "answered": "offline"})
	}
	b, _ := json.Marshal(p)
	var pm map[string]any
	_ = json.Unmarshal(b, &pm)
	a.printProfileMap(pm, sdkNames, "offline, list "+ix.ListVersion)
	return ExitOK
}

func findCompany(ix *lookup.Index, q string) *lookup.Company {
	lq := strings.ToLower(strings.TrimSpace(q))
	if c := ix.Company(lq); c != nil {
		return c
	}
	for _, c := range ix.Companies() {
		if strings.ToLower(c.Name) == lq || strings.ReplaceAll(strings.ToLower(c.Name), " ", "-") == lq {
			return c
		}
	}
	for _, c := range ix.Companies() {
		for _, d := range c.Domains {
			if d == lq {
				return c
			}
		}
	}
	return nil
}

func sdksFor(companyID string) []string {
	m, err := data.SDKs()
	if err != nil {
		return nil
	}
	var out []string
	for _, s := range m.SDKs {
		if s.Company == companyID {
			out = append(out, s.Name)
		}
	}
	return out
}

func (a *App) printProfileMap(p map[string]any, sdkNames []string, origin string) {
	str := func(k string) string {
		if v, ok := p[k].(string); ok {
			return v
		}
		return ""
	}
	list := func(k string) []string {
		var out []string
		if xs, ok := p[k].([]any); ok {
			for _, x := range xs {
				if s, ok := x.(string); ok {
					out = append(out, s)
				}
			}
		}
		return out
	}
	w := a.Out
	title := str("name")
	if par := str("parent"); par != "" && par != title {
		title += a.dim(" · part of " + par)
	}
	fmt.Fprintln(w, a.bold(title))
	line := str("role_label")
	if r := str("risk"); r != "" {
		line += " · " + r + " risk"
	}
	if dc, ok := p["data_collector"].(bool); ok {
		if dc {
			line += " · data collector"
		} else {
			line += " · not a data collector"
		}
	}
	fmt.Fprintln(w, line)
	if d := str("does"); d != "" {
		fmt.Fprintf(w, "\n%s\n", d)
	}
	if c := list("typically_collects"); len(c) > 0 {
		fmt.Fprintln(w, "\nSuch services typically collect:")
		for _, x := range c {
			fmt.Fprintf(w, "  • %s\n", x)
		}
	}
	if d := list("domains"); len(d) > 0 {
		fmt.Fprintf(w, "\nAddresses: %s\n", strings.Join(d, ", "))
	}
	s := list("sdks")
	if len(sdkNames) > 0 {
		s = sdkNames // names read better than ids
	}
	if len(s) > 0 {
		fmt.Fprintf(w, "SDKs: %s\n", strings.Join(s, ", "))
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, a.dim("Answered "+origin+"."))
}

// companyID is the shape of a company id the API takes.
var companyID = regexp.MustCompile(`^[a-z0-9-]+$`)
