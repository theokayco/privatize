// Package report writes a scan as a self-contained HTML page (inline styles, no outside files, nothing fetched)
// or as CSV.
package report

import (
	"encoding/csv"
	"fmt"
	"html/template"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/config"
	"github.com/theokayco/privatize/cli/internal/scan"
)

// Info is what the page says about how it was made.
type Info struct {
	Version   string
	Generated time.Time
}

// CSV writes one row per data collector.
func CSV(w io.Writer, s scan.Summary) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"rank", "company_id", "company", "parent", "role", "role_label", "risk", "tracking_requests",
		"share_of_tracking_requests", "devices", "top_addresses", "list_version", "updated_at"})
	for _, c := range s.Companies {
		id, parent, risk := "", "", ""
		if c.ID != nil {
			id = *c.ID
		}
		if c.Parent != nil {
			parent = *c.Parent
		}
		if c.Risk != nil {
			risk = *c.Risk
		}
		var hosts []string
		for _, h := range c.TopHosts {
			hosts = append(hosts, h.Host)
		}
		_ = cw.Write([]string{strconv.Itoa(c.Rank), id, c.Name, parent, c.Role, c.RoleLabel, risk, strconv.Itoa(c.TrackingRequests),
			strconv.FormatFloat(c.Share, 'f', 4, 64), strings.Join(c.Devices, " "), strings.Join(hosts, " "), s.ListVersion, s.UpdatedAt})
	}
	cw.Flush()
	return cw.Error()
}

// Number writes 1204 as "1,204".
func Number(n int) string {
	s := strconv.Itoa(n)
	if n < 0 {
		return "-" + Number(-n)
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// Percent writes 0.2512 as "25%" (and small shares as "<1%").
func Percent(f float64) string {
	if f > 0 && f < 0.005 {
		return "<1%"
	}
	return strconv.Itoa(int(math.Round(f*100))) + "%"
}

// Plural picks the word for a count.
func Plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// Span writes the time a scan covers, or "".
func Span(s scan.Summary) string {
	if s.From == nil || s.To == nil {
		return ""
	}
	a, b := s.From.Local(), s.To.Local()
	if a.Format("2006-01-02") == b.Format("2006-01-02") {
		return a.Format("2 Jan 2006, 15:04") + " – " + b.Format("15:04")
	}
	return a.Format("2 Jan 2006, 15:04") + " – " + b.Format("2 Jan 2006, 15:04")
}

type page struct {
	S         scan.Summary
	Info      Info
	Sources   string
	Span      string
	FileNames string
	MaxShare  float64
	AppSite   string
}

// HTML writes the report page.
func HTML(w io.Writer, s scan.Summary, info Info) error {
	var names []string
	for _, f := range s.Files {
		names = append(names, baseName(f.Path))
	}
	var src []string
	for _, x := range s.Sources {
		src = append(src, x.Name+" ("+x.License+")")
	}
	p := page{S: s, Info: info, Sources: strings.Join(src, " · "), Span: Span(s), FileNames: strings.Join(names, ", "), AppSite: config.AppSite}
	for _, c := range s.Companies {
		p.MaxShare = math.Max(p.MaxShare, c.Share)
	}
	return tmpl.Execute(w, p)
}

func baseName(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

var tmpl = template.Must(template.New("report").Funcs(template.FuncMap{
	"num":    Number,
	"pct":    Percent,
	"plural": Plural,
	"bar": func(share, max float64) string {
		if max <= 0 {
			return "0"
		}
		return strconv.FormatFloat(math.Max(2, share/max*100), 'f', 1, 64)
	},
	"risk": func(r *string) string {
		if r == nil {
			return ""
		}
		return *r
	},
	"date": func(t time.Time) string { return t.Local().Format("2 Jan 2006, 15:04") },
	"join": strings.Join,
	"inc":  func(i int) int { return i + 1 },
	"str": func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	},
	"hosts": func(h []scan.HostCount) string {
		var o []string
		for _, x := range h {
			o = append(o, x.Host)
		}
		return strings.Join(o, ", ")
	},
	"dlabel": func(n int) string { return fmt.Sprintf("%d %s", n, Plural(n, "device", "devices")) },
}).Parse(pageHTML))

const pageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light">
<meta name="referrer" content="no-referrer">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">
<title>Privatize report · {{num .S.TrackingRequests}} tracking requests to {{num .S.DataCollectors}} data collectors</title>
<style>
:root { color-scheme: light; --bg: #F2F2F7; --card: #FFFFFF; --fill: rgba(118,118,128,.12); --ink: #1D1D1F; --text2: #6E6E73;
  --line: rgba(60,60,67,.14); --link: #0066CC; --blue: #007AFF; --green: #34C759; --orange: #FF9500; --red: #FF3B30; --radius: 24px;
  --sans: -apple-system, BlinkMacSystemFont, "SF Pro Display", "SF Pro Text", "Inter Tight", "Inter", system-ui, "Segoe UI", Roboto, sans-serif;
  --mono: ui-monospace, "SF Mono", Menlo, Consolas, monospace; }
*, *::before, *::after { box-sizing: border-box; margin: 0; padding: 0; }
body { background: var(--bg); color: var(--ink); font: 400 17px/1.47 var(--sans); letter-spacing: -0.01em; -webkit-font-smoothing: antialiased; }
a { color: var(--link); text-decoration: none; }
.wrap { max-width: 960px; margin: 0 auto; padding: 40px 24px 64px; }
.brand { font-weight: 600; font-size: 17px; letter-spacing: -0.02em; display: flex; gap: 8px; align-items: baseline; }
.brand span { color: var(--text2); font-weight: 400; }
h1 { font-size: clamp(34px, 6vw, 56px); line-height: 1.05; letter-spacing: -0.035em; font-weight: 600; margin: 48px 0 16px; max-width: 14em; }
.sub { color: var(--text2); font-size: 17px; }
.totals { display: grid; grid-template-columns: repeat(auto-fit, minmax(190px, 1fr)); gap: 16px; margin: 40px 0 56px; }
.card { background: var(--card); border-radius: var(--radius); padding: 24px 28px; }
.stat b { display: block; font-size: 40px; line-height: 1.1; letter-spacing: -0.03em; font-weight: 600; }
.stat span { color: var(--text2); font-size: 15px; }
.lead { font-size: 21px; line-height: 1.38; letter-spacing: -0.02em; margin: 0 0 24px; }
h2 { font-size: 28px; letter-spacing: -0.025em; font-weight: 600; margin: 56px 0 8px; }
.h2sub { color: var(--text2); margin-bottom: 24px; }
.co { margin-bottom: 16px; }
.co-head { display: grid; grid-template-columns: 40px 1fr auto; gap: 12px; align-items: baseline; }
.rank { color: var(--text2); font-variant-numeric: tabular-nums; font-size: 15px; }
.name { font-size: 21px; font-weight: 600; letter-spacing: -0.02em; }
.parent { color: var(--text2); font-weight: 400; font-size: 15px; }
.count { font-variant-numeric: tabular-nums; font-weight: 600; font-size: 21px; text-align: right; }
.count small { display: block; color: var(--text2); font-weight: 400; font-size: 13px; }
.meta { margin: 8px 0 0 52px; display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.pill { background: var(--fill); border-radius: 999px; padding: 3px 12px; font-size: 13px; }
.risk { font-size: 13px; color: var(--text2); display: inline-flex; align-items: center; gap: 6px; }
.dot { width: 8px; height: 8px; border-radius: 50%; background: var(--text2); display: inline-block; }
.risk-high .dot { background: var(--red); } .risk-medium .dot { background: var(--orange); } .risk-low .dot { background: var(--green); }
.bar { margin: 14px 0 0 52px; height: 6px; background: var(--fill); border-radius: 3px; overflow: hidden; }
.bar i { display: block; height: 100%; background: var(--link); border-radius: 3px; }
details { margin: 14px 0 0 52px; }
summary { cursor: pointer; color: var(--link); font-size: 15px; list-style: none; }
summary::-webkit-details-marker { display: none; }
.does { margin: 12px 0 8px; color: var(--ink); font-size: 15px; }
ul.collects { margin: 0 0 12px 18px; color: var(--text2); font-size: 15px; }
.small { color: var(--text2); font-size: 13px; }
.mono { font-family: var(--mono); font-size: 13px; }
table { width: 100%; border-collapse: collapse; font-size: 15px; }
th { text-align: left; font-weight: 500; color: var(--text2); font-size: 13px; padding: 0 12px 10px 0; }
td { padding: 12px 12px 12px 0; border-top: 0.5px solid var(--line); vertical-align: top; }
td.n { text-align: right; font-variant-numeric: tabular-nums; }
.note { color: var(--text2); font-size: 15px; margin-top: 16px; }
footer { margin-top: 64px; color: var(--text2); font-size: 13px; line-height: 1.6; }
footer p + p { margin-top: 6px; }
@media (max-width: 600px) { .meta, .bar, details { margin-left: 0; } .co-head { grid-template-columns: 28px 1fr auto; } .card { padding: 20px; } }
@media print { body { background: #fff; } .card { border: 0.5px solid var(--line); break-inside: avoid; } details { display: block; } details > * { display: block; } }
</style>
</head>
<body>
<main class="wrap">
  <div class="brand">Privatize <span>Report</span></div>
  <h1>Name the companies your house talks to.</h1>
  <p class="sub">{{if .FileNames}}From {{.FileNames}}{{end}}{{if .Span}} · {{.Span}}{{end}}{{if .S.Devices}} · {{dlabel (len .S.Devices)}}{{end}}</p>

  <section class="totals">
    <div class="card stat"><b>{{num .S.TrackingRequests}}</b><span>tracking {{plural .S.TrackingRequests "request" "requests"}}</span></div>
    <div class="card stat"><b>{{num .S.DataCollectors}}</b><span>data {{plural .S.DataCollectors "collector" "collectors"}}</span></div>
    <div class="card stat"><b>{{pct .S.Share}}</b><span>of {{num .S.Lookups}} lookups</span></div>
    {{if .S.Devices}}<div class="card stat"><b>{{len .S.Devices}}</b><span>{{plural (len .S.Devices) "device" "devices"}}</span></div>{{end}}
  </section>

  {{if .S.Companies}}
  <p class="lead">Your devices tried to reach {{num .S.DataCollectors}} data {{plural .S.DataCollectors "collector" "collectors"}} {{num .S.TrackingRequests}} {{plural .S.TrackingRequests "time" "times"}}. Here they are, most often first.</p>
  <h2>Data collectors</h2>
  <p class="h2sub">Ranked by tracking requests. Open a card to see what each kind of service typically collects.</p>
  {{range .S.Companies}}
  <article class="card co">
    <div class="co-head">
      <span class="rank">{{.Rank}}</span>
      <div><span class="name">{{.Name}}</span>{{with .Parent}} <span class="parent">· {{.}}</span>{{end}}</div>
      <div class="count">{{num .TrackingRequests}}<small>{{pct .Share}}</small></div>
    </div>
    <div class="meta">
      <span class="pill">{{.RoleLabel}}</span>
      {{with risk .Risk}}<span class="risk risk-{{.}}"><i class="dot"></i>{{.}} risk</span>{{end}}
      {{if .Devices}}<span class="small">{{dlabel (len .Devices)}}</span>{{end}}
    </div>
    <div class="bar"><i style="width: {{bar .Share $.MaxShare}}%"></i></div>
    <details>
      <summary>What it does and what such services typically collect</summary>
      {{if .Does}}<p class="does">{{.Does}}</p>{{end}}
      {{if .TypicallyCollect}}<ul class="collects">{{range .TypicallyCollect}}<li>{{.}}</li>{{end}}</ul>{{end}}
      <p class="small">Addresses: <span class="mono">{{hosts .TopHosts}}</span></p>
      {{if .Devices}}<p class="small">Devices: <span class="mono">{{join .Devices ", "}}</span></p>{{end}}
    </details>
  </article>
  {{end}}
  {{if gt .S.DataCollectors (len .S.Companies)}}<p class="note">Showing the top {{len .S.Companies}} of {{num .S.DataCollectors}} data collectors.</p>{{end}}
  {{else}}
  <p class="lead">No tracking requests in this log. Either the devices behaved, or the log holds only a short stretch.</p>
  {{end}}

  {{if .S.Devices}}
  <h2>By device</h2>
  <p class="h2sub">Devices as the log names them, usually by their address on your network.</p>
  <div class="card">
  <table>
    <thead><tr><th>Device</th><th style="text-align:right">Lookups</th><th style="text-align:right">Tracking requests</th><th>Most often</th></tr></thead>
    <tbody>
    {{range .S.Devices}}<tr><td class="mono">{{.Device}}</td><td class="n">{{num .Lookups}}</td><td class="n">{{num .TrackingRequests}}</td><td>{{range $i, $c := .TopCompanies}}{{if $i}}, {{end}}{{$c.Name}} ({{num $c.Count}}){{end}}</td></tr>
    {{end}}
    </tbody>
  </table>
  </div>
  {{end}}

  {{if .S.ScamHosts}}
  <h2>On scam lists</h2>
  <p class="h2sub">{{num .S.ScamRequests}} {{plural .S.ScamRequests "request" "requests"}} to addresses on public scam or malware lists. Lists can be wrong; worth a look.</p>
  <div class="card"><table><tbody>
  {{range .S.ScamHosts}}<tr><td class="mono">{{.Host}}</td><td class="n">{{num .Count}}</td></tr>{{end}}
  </tbody></table></div>
  {{end}}

  <footer>
    <p>Made offline by privatize {{.Info.Version}} on {{date .Info.Generated}}. Nothing in this report left your computer.</p>
    <p>List {{.S.ListVersion}} · updated {{.S.UpdatedAt}} · Sources: {{.Sources}}</p>
    <p>Roles describe what such services typically collect, not what a given app sent. <a href="{{.AppSite}}">Privatize</a> by The Okay Company.</p>
  </footer>
</main>
</body>
</html>
`
