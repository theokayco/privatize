// Command wincore writes internal/data/core.txt, the short list `privatize block --core` uses (and Windows always
// uses: its DNS Client reads the hosts file slowly, about 0.75 ms a name, and lookups wait while it does).
//
//	go run ./tools/wincore <AdAway hosts.txt>
//
// Order: first the names our lists block that belong to a data-collector company in the company map, then two kinds of
// names in AdAway's default hosts (CC BY 3.0, a curated list of the most common mobile ad and analytics addresses): the
// ones our data-collector lists hold, and the ones under those companies' listed domains. The second kind matters: our
// list says google-analytics.com, meaning everything under it, while a hosts file needs www.google-analytics.com
// spelled out. At most 4,000 names.
package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/lookup"
)

const limit = 4000

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./tools/wincore <AdAway hosts.txt>")
		os.Exit(2)
	}
	s, err := data.ParseGzip(data.EmbeddedGzip())
	check(err)
	listed := map[string]bool{}
	for _, l := range []string{"data-collectors-exact", "data-collectors"} {
		for _, h := range s.Lists[l] {
			listed[h] = true
		}
	}
	domains := map[string]bool{}
	for _, h := range s.Lists["data-collectors"] {
		domains[h] = true
	}
	protected := map[string]bool{}
	for _, p := range s.Protected {
		protected[p] = true
	}
	var out []string
	seen := map[string]bool{}
	add := func(h string) {
		if h, ok := lookup.NormalizeHost(h); ok && !seen[h] && !protected[h] && !lookup.IsIP(h) && strings.Contains(h, ".") && len(out) < limit {
			seen[h] = true
			out = append(out, h)
		}
	}
	// 1. The company map's data collectors.
	owned := map[string]bool{}
	for _, c := range s.Companies {
		if c.DataCollector {
			for _, d := range c.Domains {
				owned[d] = true
			}
		}
	}
	var first []string
	for h := range listed { // only names our lists block: a company's own site (hubspot.com, say) stays reachable
		for _, suf := range lookup.Suffixes(h) {
			if owned[suf] {
				first = append(first, h)
				break
			}
		}
	}
	sort.Strings(first)
	for _, h := range first {
		add(h)
	}
	companies := len(out)
	// 2. AdAway's default hosts, where our lists have the name too.
	f, err := os.Open(os.Args[1])
	check(err)
	defer f.Close()
	ours := func(h string) bool { // under a listed domain of a data-collector company
		var known, blocked bool
		for _, suf := range lookup.Suffixes(h) {
			known, blocked = known || owned[suf], blocked || domains[suf]
		}
		return known && blocked && !oneCustomer(h)
	}
	var second, third []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if h := strings.ToLower(fields[1]); listed[h] {
			second = append(second, h)
		} else if ours(h) {
			third = append(third, h)
		}
	}
	check(sc.Err())
	sort.Strings(second)
	for _, h := range second {
		add(h)
	}
	sort.Strings(third)
	before := len(out)
	for _, h := range third {
		add(h)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# The core list for `privatize block --core` and Windows: %d names, written by tools/wincore.\n", len(out))
	fmt.Fprintf(&b, "# %d from the data-collector companies in the Privatize company map (CC BY-SA 4.0), then names from\n", companies)
	fmt.Fprintf(&b, "# AdAway's default hosts (https://github.com/AdAway/adaway.github.io, CC BY 3.0) that our lists also block.\n")
	fmt.Fprintf(&b, "# Lists %s.\n", s.ListVersion)
	for _, h := range out {
		b.WriteString(h + "\n")
	}
	dst := filepath.Join("internal", "data", "core.txt")
	check(os.WriteFile(dst, []byte(b.String()), 0o644))
	fmt.Printf("wrote %s: %d names (%d from the company map, %d under its companies' domains)\n", dst, len(out), companies, len(out)-before)
}

// oneCustomer is an address made for one customer, not one everybody's apps ask for (as in tools/compactlist).
func oneCustomer(h string) bool {
	first, _, _ := strings.Cut(h, ".")
	digits := 0
	for _, c := range first {
		if c >= '0' && c <= '9' {
			digits++
		}
	}
	return digits >= 4 || len(first) >= 16
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "wincore:", err)
		os.Exit(1)
	}
}
