package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/api"
	"github.com/theokayco/privatize/cli/internal/logs"
	"github.com/theokayco/privatize/cli/internal/lookup"
	"github.com/theokayco/privatize/cli/internal/notify"
)

type watcher struct {
	a        *App
	ix       *lookup.Index
	parser   *logs.Parser
	seen     map[string]bool // company keys already seen
	scamSeen map[string]bool
	feed     map[string]bool
	cache    map[string]lookup.Result
	jsonOut  bool
	notify   bool
	alerts   int
}

func (a *App) watch(args []string) int {
	f := a.newFlags("watch", "watch <log-file> [--notify] [--from-start] [--json]",
		`Follows a DNS log as it grows (like tail -F, through log rotation) and says the first time a device
reaches a data collector that wasn't in the log before. With --notify it also shows a desktop notification.

Companies already in the log when watch starts count as known; --from-start reports them too.

Free and offline: companies are named from the built-in map, and addresses on the built-in scam list are
flagged. With CLI Pro, the hourly scam feed is downloaded too (only the feed comes in; nothing from your log
goes out) so newer scam addresses are flagged as well.`,
		`  privatize watch /var/log/pihole/pihole.log --notify
  privatize watch /opt/AdGuardHome/data/querylog.json
  privatize watch /var/log/named/query.log --json >> alerts.jsonl`).withJSON()
	notifyFlag := f.Bool("notify", false, "show a desktop notification for each alert")
	fromStart := f.Bool("from-start", false, "report companies already in the log, not only new ones")
	format := f.String("format", "auto", "log format: auto, pihole, dnsmasq, adguard, bind, unbound, csv, plain, text")
	interval := f.Duration("interval", time.Second, "how often to look for new lines")
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	if len(pos) != 1 {
		return a.usageError("watch", "give one log file to follow")
	}
	fm, err := logs.ParseFormat(*format)
	if err != nil {
		return a.usageError("watch", err.Error())
	}
	path := pos[0]
	file, err := os.Open(path)
	if err != nil {
		return a.fail("watch", err)
	}
	defer func() { file.Close() }()
	ix, _, code := a.index("watch")
	if code >= 0 {
		return code
	}
	w := &watcher{a: a, ix: ix, seen: map[string]bool{}, scamSeen: map[string]bool{}, cache: map[string]lookup.Result{},
		jsonOut: *f.json, notify: *notifyFlag}

	// Pick the format from the start of the file.
	if fm == "" {
		head := make([]byte, 64*1024)
		nr, _ := io.ReadFull(file, head)
		fm = logs.DetectBytes(head[:nr])
		if nr == 0 {
			fm = logs.Dnsmasq
		}
	}
	w.parser = logs.NewParser(fm, a.Now())
	if fm == logs.CSV {
		head := make([]byte, 64*1024)
		nr, _ := file.ReadAt(head, 0)
		w.parser.Prime(head[:nr])
	}

	// Learn what's already there (the last 32 MB), quietly unless --from-start.
	info, err := file.Stat()
	if err != nil {
		return a.fail("watch", err)
	}
	start := int64(0)
	if info.Size() > 32<<20 {
		start = info.Size() - 32<<20
	}
	if _, err := file.Seek(start, io.SeekStart); err != nil {
		return a.fail("watch", err)
	}
	existing, _ := io.ReadAll(file)
	if start > 0 {
		if i := bytes.IndexByte(existing, '\n'); i >= 0 {
			existing = existing[i+1:]
		}
	}
	offset := info.Size()
	w.lines(existing, !*fromStart)

	// CLI Pro: the scam feed.
	c, source := a.client()
	feedNote := "Scam alerts use the built-in list. CLI Pro adds the hourly scam feed."
	var lastFeed time.Time
	loadFeed := func() {
		if source == "" {
			return
		}
		domains, version, err := c.Feed(a.ctx)
		lastFeed = a.Now()
		if err != nil {
			var p *api.Problem
			if errors.As(err, &p) && p.Code == "cli_pro_only" {
				source = ""
				return
			}
			fmt.Fprintln(a.Err, a.dim("Couldn't download the scam feed this time: "+err.Error()))
			return
		}
		w.feed = make(map[string]bool, len(domains))
		for _, d := range domains {
			w.feed[d] = true
		}
		feedNote = fmt.Sprintf("Scam alerts use the built-in list and the CLI Pro feed (%s, %s).", version, n(len(domains), "name", "names"))
	}
	loadFeed()

	if !w.jsonOut {
		fmt.Fprintf(a.Out, "Watching %s (%s). %s known so far.\n", path, fm.Label(path), n(len(w.seen), "data collector", "data collectors"))
		fmt.Fprintln(a.Out, a.dim(feedNote+" Nothing from the log is sent anywhere. Ctrl-C stops."))
	}
	began := a.Now()
	var partial []byte
	buf := make([]byte, 256*1024)
	for {
		select {
		case <-a.ctx.Done():
			if !w.jsonOut {
				fmt.Fprintf(a.Out, "\nWatched for %s: %s.\n", a.Now().Sub(began).Round(time.Second), n(w.alerts, "alert", "alerts"))
			}
			return ExitOK
		case <-time.After(*interval):
		}
		if source != "" && a.Now().Sub(lastFeed) > time.Hour {
			loadFeed()
		}
		// Rotation or truncation: start again from the top of the new file.
		if st, err := os.Stat(path); err == nil {
			cur, _ := file.Stat()
			if cur != nil && !os.SameFile(st, cur) {
				if nf, err := os.Open(path); err == nil {
					file.Close()
					file, offset, partial = nf, 0, nil
				}
			} else if st.Size() < offset {
				offset, partial = 0, nil
			}
		}
		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			continue
		}
		for {
			nr, err := file.Read(buf)
			if nr > 0 {
				offset += int64(nr)
				chunk := append(partial, buf[:nr]...)
				last := bytes.LastIndexByte(chunk, '\n')
				if last >= 0 {
					w.lines(chunk[:last+1], false)
					partial = append([]byte(nil), chunk[last+1:]...)
				} else {
					partial = chunk
				}
			}
			if err != nil || nr == 0 {
				break
			}
		}
	}
}

func (w *watcher) resolve(host string) lookup.Result {
	if r, ok := w.cache[host]; ok {
		return r
	}
	r := w.ix.Resolve(host)
	if len(w.cache) > 200000 {
		w.cache = map[string]lookup.Result{}
	}
	w.cache[host] = r
	return r
}

func (w *watcher) lines(b []byte, quiet bool) {
	for _, line := range strings.Split(string(b), "\n") {
		if line == "" {
			continue
		}
		for _, e := range w.parser.Line(line) {
			w.event(e, quiet)
		}
	}
}

func (w *watcher) inFeed(host string) bool {
	if w.feed == nil {
		return false
	}
	for _, s := range lookup.Suffixes(host) {
		if w.feed[s] {
			return true
		}
	}
	return false
}

func (w *watcher) event(e logs.Event, quiet bool) {
	r := w.resolve(e.Host)
	if r.Error != "" {
		return
	}
	if r.Kind == "scam" || (r.Kind != "protected" && w.inFeed(r.Host)) {
		if !w.scamSeen[r.Host] {
			w.scamSeen[r.Host] = true
			if !quiet {
				w.alert(e, r, "scam")
			}
		}
		return
	}
	if r.Kind != "data_collector" || r.Company == nil {
		return
	}
	key := r.Company.Key()
	if w.seen[key] {
		return
	}
	w.seen[key] = true
	if !quiet {
		w.alert(e, r, "new_data_collector")
	}
}

func (w *watcher) alert(e logs.Event, r lookup.Result, kind string) {
	w.alerts++
	a := w.a
	t := e.Time
	if t.IsZero() {
		t = a.Now()
	}
	if w.jsonOut {
		b, _ := json.Marshal(map[string]any{"time": t.Format(time.RFC3339), "event": kind, "host": r.Host, "device": e.Client,
			"company": r.Company, "kind": r.Kind})
		fmt.Fprintln(a.Out, string(b))
	}
	from := ""
	if e.Client != "" {
		from = " from " + e.Client
	}
	var title, msg string
	if kind == "scam" {
		title = "Scam list: " + r.Host
		msg = r.Host + from + " is on a scam, phishing or malware list."
		if !w.jsonOut {
			fmt.Fprintf(a.Out, "%s  %s%s  %s\n", t.Local().Format("15:04:05"), a.bold("On a scam list: "+r.Host), from, a.dim("Lists can be wrong; worth a look."))
		}
	} else {
		desc := r.Company.RoleLabel
		if rt := r.Company.RiskText(); rt != "" {
			desc += " · " + rt + " risk"
		}
		title = "New data collector: " + r.Company.Name
		msg = desc + " · " + r.Host + from
		if !w.jsonOut {
			fmt.Fprintf(a.Out, "%s  New data collector: %s · %s · %s%s\n", t.Local().Format("15:04:05"), a.bold(r.Company.Name), desc, r.Host, from)
		}
	}
	if w.notify {
		if err := notify.Send(title, msg); err != nil && !w.jsonOut {
			fmt.Fprintln(a.Err, a.dim("Couldn't show a desktop notification: "+err.Error()))
			w.notify = false
		}
	}
}
