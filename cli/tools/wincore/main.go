// Command wincore writes internal/data/core.txt, the short list `privatize block --core` uses (and Windows always
// uses: its DNS Client reads the hosts file slowly, about 0.75 ms a name, and lookups wait while it does).
//
//	go run ./tools/wincore <AdAway hosts.txt>
//
// Order: first the names our lists block that belong to a data-collector company in the company map, then the names in AdAway's default hosts (CC BY 3.0, a curated list of the most common
// mobile ad and analytics addresses) that are also in our data-collector lists. At most 4,000 names.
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
	var second []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && !strings.HasPrefix(fields[0], "#") && listed[strings.ToLower(fields[1])] {
			second = append(second, strings.ToLower(fields[1]))
		}
	}
	check(sc.Err())
	sort.Strings(second)
	for _, h := range second {
		add(h)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# The core list for `privatize block --core` and Windows: %d names, written by tools/wincore.\n", len(out))
	fmt.Fprintf(&b, "# %d from the data-collector companies in the Privatize company map (CC BY-SA 4.0), then names from\n", companies)
	fmt.Fprintf(&b, "# AdAway's default hosts (https://github.com/AdAway/adaway.github.io, CC BY 3.0) that our lists also hold.\n")
	fmt.Fprintf(&b, "# Lists %s.\n", s.ListVersion)
	for _, h := range out {
		b.WriteString(h + "\n")
	}
	dst := filepath.Join("internal", "data", "core.txt")
	check(os.WriteFile(dst, []byte(b.String()), 0o644))
	fmt.Printf("wrote %s: %d names (%d from the company map)\n", dst, len(out), companies)
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "wincore:", err)
		os.Exit(1)
	}
}
