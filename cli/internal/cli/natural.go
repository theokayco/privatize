package cli

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/lookup"
)

// natural answers `privatize facebook.com` and `privatize meta`: an address or a company where a command would be.
func (a *App) natural(args []string) (int, bool) {
	first := args[0]
	if strings.HasPrefix(first, "-") {
		return 0, false
	}
	if fi, err := os.Stat(first); err == nil && fi.Mode().IsRegular() && !strings.Contains(first, "://") {
		fmt.Fprintf(a.Err, "%s is a file. To read it as a DNS log: privatize scan %s\n", first, quoteArg(first))
		return ExitUsage, true
	}
	if h, ok := lookup.NormalizeHost(first); ok && strings.Contains(h, ".") {
		return a.who(args), true
	}
	var words []string
	for _, x := range args {
		if !strings.HasPrefix(x, "-") {
			words = append(words, x)
		}
	}
	ix, _, err := data.Index()
	if err != nil {
		return 0, false
	}
	q := strings.Join(words, " ")
	if findCompany(ix, q) != nil || len(similarCompanies(ix, q)) > 0 {
		return a.company(args), true
	}
	return 0, false
}

// similarCompanies are the companies a name means without being one: a parent ("google"), the name in an address
// ("facebook" in facebook.net), or a whole word of a name ("firebase").
func similarCompanies(ix *lookup.Index, q string) []*lookup.Company {
	q = strings.ToLower(strings.TrimSpace(q))
	if len(q) < 2 {
		return nil
	}
	var out []*lookup.Company
	for _, c := range ix.Companies() {
		hit := c.Parent != nil && strings.ToLower(*c.Parent) == q
		for _, w := range strings.FieldsFunc(strings.ToLower(c.Name), func(r rune) bool { return strings.ContainsRune(" ()/&,", r) }) {
			hit = hit || w == q
		}
		for _, d := range c.Domains {
			reg := lookup.Registrable(d, ix.SharedEndings())
			label, _, _ := strings.Cut(reg, ".")
			hit = hit || label == q
		}
		if hit {
			out = append(out, c)
		}
	}
	return out
}

// closestCompany is the company whose name is a typo away ("appsflier").
func closestCompany(ix *lookup.Index, q string) *lookup.Company {
	q = strings.ToLower(strings.TrimSpace(q))
	limit := 1
	if len(q) > 5 {
		limit = 2
	}
	var best *lookup.Company
	for _, c := range ix.Companies() {
		for _, name := range []string{c.ID, strings.ToLower(c.Name)} {
			if d := distance(q, name); d <= limit {
				best, limit = c, d-1
			}
		}
	}
	return best
}

func (a *App) companyList(ix *lookup.Index, m data.Meta, list []*lookup.Company, asJSON bool) int {
	list = append([]*lookup.Company(nil), list...)
	sort.SliceStable(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	if asJSON {
		out := make([]lookup.Profile, 0, len(list))
		for _, c := range list {
			out = append(out, ix.Profile(c))
		}
		return a.writeJSON(map[string]any{"object": "list", "count": len(out), "data": out, "list_version": ix.ListVersion,
			"updated_at": ix.UpdatedAt, "sources": ix.Sources})
	}
	var rows [][]string
	for _, c := range list {
		s := ix.Summary(c)
		name, risk := c.Name, "—"
		if c.Parent != nil && *c.Parent != c.Name {
			name += a.dim(" (" + *c.Parent + ")")
		}
		if r := s.RiskText(); r != "" {
			risk = r
		}
		rows = append(rows, []string{name, s.RoleLabel, risk, "privatize company " + c.ID})
	}
	a.table(a.Out, []string{"Company", "What it is", "Risk", "More"}, rows)
	fmt.Fprintln(a.Out)
	fmt.Fprintln(a.Out, a.dim(fmt.Sprintf("%s. %s", n(len(list), "company", "companies"), a.dataLine(m))))
	return ExitOK
}

// whoCard answers about one address in full: whose it is, what that company does, and whether it's blocked here.
func (a *App) whoCard(ix *lookup.Index, r lookup.Result, m data.Meta) {
	w := a.Out
	fmt.Fprintf(w, "\n  %s\n", a.bold(r.Host))
	if r.Company != nil {
		line := r.Company.Name
		if r.Company.Parent != nil && *r.Company.Parent != r.Company.Name {
			line += " (" + *r.Company.Parent + ")"
		}
		if r.Company.RoleLabel != "" && !(r.Company.Fallback && strings.EqualFold(r.Company.RoleLabel, kindWords[r.Kind])) {
			line += " · " + r.Company.RoleLabel
		}
		if t := r.Company.RiskText(); t != "" {
			line += " · " + t + " risk"
		}
		fmt.Fprintf(w, "  %s · %s\n", line, a.kind(r.Kind))
	} else {
		fmt.Fprintf(w, "  %s\n", upperFirst(kindWords[r.Kind]))
	}
	about := ""
	switch {
	case r.Kind == "unlisted":
		about = "We don't know it as a data collector. That isn't proof that it doesn't collect anything."
	case r.Kind == "protected":
		about = "People rely on it, for signing in or for the system itself, so privatize never blocks or reports it."
	case r.Company != nil && r.Company.ID != nil:
		about = ix.Profile(ix.Company(*r.Company.ID)).Does
	}
	if about != "" {
		fmt.Fprintln(w)
		for _, l := range wrap(about, min(a.columns(), 92)-4) {
			fmt.Fprintln(w, "  "+l)
		}
	}
	if under := addressesUnder(ix, r.Host); r.Kind == "unlisted" && len(under) > 0 {
		fmt.Fprintln(w, "\n  These addresses under it do collect data:")
		for _, u := range under {
			fmt.Fprintf(w, "    %s %s\n", fit(u[0], 32), a.dim(u[1]))
		}
	}
	if s := a.blockedHere(r); s != "" {
		fmt.Fprintf(w, "\n  %s\n", s)
	}
	fmt.Fprintln(w)
	if r.Company != nil && r.Company.ID != nil {
		fmt.Fprintln(w, a.dim("  What it collects: privatize company "+*r.Company.ID))
	}
	fmt.Fprintln(w, a.dim("  "+a.dataLine(m)))
}

func (a *App) kind(k string) string {
	if k == "data_collector" || k == "scam" {
		return a.bold(kindWords[k])
	}
	return kindWords[k]
}

// blockedHere says whether this computer blocks an address now; empty when there's nothing useful to say.
func (a *App) blockedHere(r lookup.Result) string {
	bad := r.Kind == "data_collector" || r.Kind == "scam"
	on, _ := a.blockingNow()
	if !on {
		if r.Kind != "data_collector" {
			return ""
		}
		return a.dim("○") + " Not blocked: blocking is off. Turn it on with: " + a.adminCommand("block on")
	}
	app := a.appBlocks()
	if !app {
		if until, ok := filter.LoadAllowed().Until(r.Host, a.Now()); ok {
			when := "for good"
			if until > 0 {
				when = "until " + time.Unix(until, 0).Local().Format("3:04 PM")
			}
			return a.dim("○") + " Unblocked here " + when + ". Block it again with: privatize allow " + r.Host + " --remove"
		}
	}
	blocked := false
	if set := a.blockedSet(); set != nil { // the hosts file
		blocked = set[r.Host]
	} else {
		rules := a.appRules
		if rules == nil {
			rules, _ = filterRules()
		}
		if rules != nil {
			blocked, _ = rules.Blocked(r.Host)
		}
	}
	switch {
	case blocked && app:
		return a.green("●") + " Blocked on " + thisComputerInText() + " by the Privatize app"
	case blocked:
		return a.green("●") + " Blocked on " + thisComputerInText() + a.dim(" · Need it? privatize allow "+r.Host)
	case bad && !app: // the app's own lists can hold more than the ones here
		return a.dim("○") + " Not blocked on " + thisComputerInText()
	}
	return ""
}

func (a *App) columns() int {
	if a.Width > 0 {
		return a.Width
	}
	w, _ := terminalSize()
	if w < 40 {
		return 80
	}
	return w
}

// wrap breaks text at spaces into lines of at most width characters.
func wrap(s string, width int) []string {
	var out []string
	line := ""
	for _, w := range strings.Fields(s) {
		if line != "" && visibleLen(line)+1+visibleLen(w) > width {
			out = append(out, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += w
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
