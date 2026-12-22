// Package logs reads DNS logs: Pi-hole and dnsmasq (routers, syslog), AdGuard Home's querylog.json, BIND query
// logs, Unbound logs, Pi-hole CSV exports, plain one-name-per-line files, and any other text (names found in it).
// Everything is read locally; nothing is sent anywhere.
package logs

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/lookup"
)

// Event is one DNS question: which name, from which device, when.
type Event struct {
	Time   time.Time // zero when the log doesn't say
	Host   string    // as written in the log; the lookup normalizes it
	Client string    // device address, "" when the log doesn't say
	Type   string    // A, AAAA, HTTPS…, "" when unknown
	// Aliases is set for an answer rather than a question: the names Host points to (its CNAME chain), in order.
	Aliases []string
	// Blocked is set by privatize's own lookup filter, which knows: it answered this one itself.
	Blocked bool
}

// Format names a log format.
type Format string

// The formats.
const (
	Dnsmasq Format = "dnsmasq" // Pi-hole's pihole.log, routers, syslog
	AdGuard Format = "adguard" // AdGuard Home querylog.json (JSON lines)
	BIND    Format = "bind"
	Unbound Format = "unbound"
	CSV     Format = "csv" // Pi-hole v6 export and other CSV with a domain column
	Plain   Format = "plain"
	Text    Format = "text" // any text: names found in it
)

// Formats lists every format, for --format.
var Formats = []Format{Dnsmasq, AdGuard, BIND, Unbound, CSV, Plain, Text}

// Label is the format's name for people.
func (f Format) Label(fileName string) string {
	switch f {
	case Dnsmasq:
		if strings.Contains(strings.ToLower(fileName), "pihole") || strings.Contains(strings.ToLower(fileName), "pi-hole") {
			return "Pi-hole log"
		}
		return "dnsmasq log"
	case AdGuard:
		return "AdGuard Home query log"
	case BIND:
		return "BIND query log"
	case Unbound:
		return "Unbound log"
	case CSV:
		return "CSV export"
	case Plain:
		return "list of names"
	default:
		return "text"
	}
}

// ParseFormat reads a --format value.
func ParseFormat(s string) (Format, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "auto":
		return "", nil
	case "pihole", "pi-hole", "dnsmasq", "syslog", "router":
		return Dnsmasq, nil
	case "adguard", "adguardhome", "querylog":
		return AdGuard, nil
	}
	for _, f := range Formats {
		if string(f) == s {
			return f, nil
		}
	}
	return "", fmt.Errorf("unknown format %q (pick auto, pihole, dnsmasq, adguard, bind, unbound, csv, plain or text)", s)
}

// Stats counts what a reader saw.
type Stats struct {
	Format Format
	Lines  int
	Events int
}

// Read reads a whole log (gzip is opened transparently), detecting the format unless one is given, and calls fn
// for each event.
func Read(r io.Reader, format Format, now time.Time, fn func(Event)) (Stats, error) {
	br := bufio.NewReaderSize(r, 1<<16)
	if head, _ := br.Peek(2); len(head) == 2 && head[0] == 0x1f && head[1] == 0x8b {
		zr, err := gzip.NewReader(br)
		if err != nil {
			return Stats{}, fmt.Errorf("this looks like a gzip file but doesn't open: %w", err)
		}
		defer zr.Close()
		br = bufio.NewReaderSize(zr, 1<<16)
	}
	sc := bufio.NewScanner(br)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)

	// Look at the start to pick a format, then go on line by line.
	var head []string
	for len(head) < 200 && sc.Scan() {
		head = append(head, sc.Text())
	}
	if err := sc.Err(); err != nil {
		return Stats{}, err
	}
	if format == "" {
		format = Detect(head)
	}
	st := Stats{Format: format}
	p := NewParser(format, now)
	emit := func(line string) {
		st.Lines++
		for _, e := range p.Line(line) {
			st.Events++
			fn(e)
		}
	}
	for _, l := range head {
		emit(l)
	}
	for sc.Scan() {
		emit(sc.Text())
	}
	return st, sc.Err()
}

// Detect picks a format from the first lines of a log.
func Detect(lines []string) Format {
	var nonEmpty []string
	for _, l := range lines {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
			nonEmpty = append(nonEmpty, l)
		}
	}
	if len(nonEmpty) == 0 {
		return Plain
	}
	count := func(re *regexp.Regexp) int {
		n := 0
		for _, l := range nonEmpty {
			if re.MatchString(l) {
				n++
			}
		}
		return n
	}
	first := strings.TrimSpace(nonEmpty[0])
	if strings.HasPrefix(first, "{") && strings.Contains(first, `"QH"`) {
		return AdGuard
	}
	if csvHeader(first) != nil {
		return CSV
	}
	switch {
	case count(reDnsmasq) > 0:
		return Dnsmasq
	case count(reBIND) > 0:
		return BIND
	case count(reUnbound) > 0:
		return Unbound
	}
	plain := 0
	for _, l := range nonEmpty {
		if isPlainHost(l) {
			plain++
		}
	}
	if plain*10 >= len(nonEmpty)*8 {
		return Plain
	}
	return Text
}

// Parser turns lines into events.
type Parser struct {
	format Format
	now    time.Time
	cols   map[string]int // CSV columns
}

// Prime gives the parser the start of the file, for formats that name their columns in the first line (CSV): a
// reader that starts mid-file (live, watch on a large log) never sees that line.
func (p *Parser) Prime(head []byte) {
	if p.cols != nil {
		return
	}
	for _, l := range strings.Split(string(head), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			p.cols = csvHeader(l)
			return
		}
	}
}

// NewParser makes a parser for one format. now places syslog times that carry no year.
func NewParser(f Format, now time.Time) *Parser {
	if now.IsZero() {
		now = time.Now()
	}
	return &Parser{format: f, now: now}
}

var (
	reDnsmasq = regexp.MustCompile(`\bquery\[([A-Za-z0-9]+)\]\s+(\S+)\s+from\s+(\S+)`)
	// BIND: "client @0x7f.. 192.168.1.20#53212 (host): query: host IN A +E(0)K (192.168.1.1)"
	reBIND       = regexp.MustCompile(`\bquery:\s+(\S+)\s+IN\s+([A-Za-z0-9]+)\b`)
	reBINDClient = regexp.MustCompile(`\bclient\s+(?:@\S+\s+)?([0-9A-Fa-f.:]+)#\d+`)
	// Unbound with log-queries: "info: 192.168.1.20 graph.facebook.com. A IN" (replies carry more after IN).
	reUnbound  = regexp.MustCompile(`\binfo:\s+([0-9A-Fa-f.:]+)\s+(\S+)\s+([A-Z0-9]+)\s+IN\s*$`)
	reEpoch    = regexp.MustCompile(`^\[(\d{9,11})(?:\.\d+)?\]`)
	reTextHost = regexp.MustCompile(`(?i)\b((?:[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9])\b`)
)

// Line parses one line. Most lines give one event or none; a text line can name several.
func (p *Parser) Line(line string) []Event {
	switch p.format {
	case Dnsmasq:
		m := reDnsmasq.FindStringSubmatch(line)
		if m == nil {
			return nil
		}
		return []Event{{Time: p.leadingTime(line), Host: m[2], Client: m[3], Type: strings.ToUpper(m[1])}}
	case BIND:
		m := reBIND.FindStringSubmatch(line)
		if m == nil {
			return nil
		}
		e := Event{Time: p.leadingTime(line), Host: m[1], Type: strings.ToUpper(m[2])}
		if c := reBINDClient.FindStringSubmatch(line); c != nil {
			e.Client = c[1]
		}
		return []Event{e}
	case Unbound:
		m := reUnbound.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil {
			return nil
		}
		return []Event{{Time: p.leadingTime(line), Host: m[2], Client: m[1], Type: m[3]}}
	case AdGuard:
		return p.adguard(line)
	case CSV:
		return p.csvLine(line)
	case Plain:
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			return nil
		}
		f := strings.Fields(t)
		return []Event{{Host: f[0]}}
	default:
		var out []Event
		t := p.leadingTime(line)
		for _, m := range reTextHost.FindAllStringSubmatchIndex(line, -1) {
			if m[0] > 0 && line[m[0]-1] == '@' {
				continue // the end of an email address
			}
			out = append(out, Event{Time: t, Host: line[m[2]:m[3]]})
		}
		return out
	}
}

func isPlainHost(l string) bool {
	f := strings.Fields(l)
	if len(f) != 1 {
		return false
	}
	h, ok := lookup.NormalizeHost(f[0])
	return ok && strings.Contains(h, ".")
}

// ---------------------------------------------------------------------------------------------------------------
// AdGuard Home

type adguardLine struct {
	T  string `json:"T"`
	QH string `json:"QH"`
	QT string `json:"QT"`
	IP string `json:"IP"`
}

func (p *Parser) adguard(line string) []Event {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "{") {
		return nil
	}
	var a adguardLine
	if json.Unmarshal([]byte(line), &a) != nil || a.QH == "" {
		return nil
	}
	t, _ := time.Parse(time.RFC3339Nano, a.T)
	return []Event{{Time: t, Host: a.QH, Client: a.IP, Type: a.QT}}
}

// ---------------------------------------------------------------------------------------------------------------
// CSV (Pi-hole v6 export and others)

func csvHeader(line string) map[string]int {
	if !strings.Contains(line, ",") {
		return nil
	}
	rec, err := csv.NewReader(strings.NewReader(line)).Read()
	if err != nil {
		return nil
	}
	cols := map[string]int{}
	for i, name := range rec {
		n := strings.ToLower(strings.Trim(strings.TrimSpace(name), "\ufeff\""))
		switch n {
		case "domain", "query", "qname", "host", "hostname", "name", "question":
			if _, ok := cols["domain"]; !ok {
				cols["domain"] = i
			}
		case "time", "timestamp", "date", "datetime":
			cols["time"] = i
		case "client", "client_ip", "client.ip", "clientip", "ip", "client ip", "device":
			if _, ok := cols["client"]; !ok {
				cols["client"] = i
			}
		case "type", "query_type", "qtype", "query type":
			cols["type"] = i
		}
	}
	if _, ok := cols["domain"]; !ok {
		return nil
	}
	return cols
}

func (p *Parser) csvLine(line string) []Event {
	if p.cols == nil {
		p.cols = csvHeader(line)
		return nil
	}
	if csvHeader(line) != nil {
		return nil // the header line itself, when the parser was primed with it
	}
	rec, err := csv.NewReader(strings.NewReader(line)).Read()
	if err != nil {
		return nil
	}
	get := func(k string) string {
		if i, ok := p.cols[k]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	host := get("domain")
	if host == "" {
		return nil
	}
	return []Event{{Time: parseAnyTime(get("time")), Host: host, Client: get("client"), Type: strings.ToUpper(get("type"))}}
}

// ---------------------------------------------------------------------------------------------------------------
// Times

var syslogLayouts = []struct {
	layout string
	n      int // characters the layout takes
	noYear bool
}{
	{"Mon Jan _2 15:04:05 2006", 24, false}, // OpenWrt logread
	{"Jan _2 15:04:05", 15, true},           // syslog, Pi-hole
	{"02-Jan-2006 15:04:05.000", 24, false}, // BIND
	{"02-Jan-2006 15:04:05", 20, false},
	{"2006-01-02 15:04:05", 19, false},
}

// leadingTime reads the time a log line starts with, or zero.
func (p *Parser) leadingTime(line string) time.Time {
	line = strings.TrimLeft(line, " ")
	if m := reEpoch.FindStringSubmatch(line); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		return time.Unix(n, 0)
	}
	if len(line) >= 20 && line[4] == '-' && line[10] == 'T' {
		end := strings.IndexByte(line, ' ')
		if end < 0 {
			end = len(line)
		}
		if t, err := time.Parse(time.RFC3339Nano, line[:end]); err == nil {
			return t
		}
	}
	for _, l := range syslogLayouts {
		if len(line) < l.n {
			continue
		}
		t, err := time.ParseInLocation(l.layout, line[:l.n], time.Local)
		if err != nil {
			continue
		}
		if l.noYear {
			t = time.Date(p.now.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.Local)
			if t.After(p.now.Add(24 * time.Hour)) {
				t = t.AddDate(-1, 0, 0)
			}
		}
		return t
	}
	return time.Time{}
}

func parseAnyTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && f > 1e8 {
		sec := int64(f)
		if f > 1e11 { // milliseconds
			return time.UnixMilli(int64(f))
		}
		return time.Unix(sec, int64((f-float64(sec))*1e9))
	}
	for _, l := range []string{time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t
		}
	}
	return time.Time{}
}

// ParseSince reads --since: a duration back from now ("24h", "7d", "2w", "90m") or a date or time.
func ParseSince(s string, now time.Time) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	if n := len(s); n > 1 {
		if v, err := strconv.Atoi(s[:n-1]); err == nil && v >= 0 {
			switch s[n-1] {
			case 'd':
				return now.Add(-time.Duration(v) * 24 * time.Hour), nil
			case 'w':
				return now.Add(-time.Duration(v) * 7 * 24 * time.Hour), nil
			}
		}
	}
	if d, err := time.ParseDuration(s); err == nil {
		return now.Add(-d), nil
	}
	for _, l := range []string{"2006-01-02", time.RFC3339, "2006-01-02 15:04", "2006-01-02T15:04"} {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("--since takes a time back from now (24h, 7d, 2w) or a date (2026-12-20)")
}

// sniff is used by watch: it keeps the start of a stream to detect its format.
func sniff(b []byte) []string {
	return strings.Split(string(bytes.TrimRight(b, "\n")), "\n")
}

// DetectBytes detects the format of a chunk of a log.
func DetectBytes(b []byte) Format { return Detect(sniff(b)) }
