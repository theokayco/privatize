// Command compactlist writes internal/data/compact.txt.gz, the list `privatize block` uses on a Mac and on Linux.
//
//	go run ./tools/compactlist <1Hosts Lite hosts.txt> <AdAway hosts.txt>
//
// macOS reads the hosts file into mDNSResponder, and the cost grows faster than the file: measured on macOS 15,
// 100,000 names took 2 s to load and 0.3 GB, 242,000 took 15 s and 1.2 GB, 488,000 took 56 s and up to 2.7 GB, and
// every lookup on the Mac waits while it loads, which it does again after each change. Linux reads the whole file on
// every lookup: 22 ms a lookup at 242,000 names, 5 ms at 40,000. So both get the names that matter most, at most limit of them: the core list, then AdAway's default hosts (the most common mobile and web ad
// and analytics addresses), then names that both our lists and 1Hosts Lite hold, then the addresses 1Hosts lists
// under the companies in our map. Names made for one customer (o123456.ingest.sentry.io) are left out: they're many
// and each is rarely asked for. Live adds whatever still gets through on the computer itself.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/lookup"
)

const limit = 40000

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: go run ./tools/compactlist <1Hosts Lite hosts.txt> <AdAway hosts.txt>")
		os.Exit(2)
	}
	s, err := data.ParseGzip(data.EmbeddedGzip())
	check(err)
	ix, _, err := data.Index()
	check(err)
	full := map[string]bool{} // what block writes elsewhere: the lists and the spelled-out addresses under them
	var order []string
	for _, l := range []string{"data-collectors-exact", "data-collectors"} {
		for _, h := range s.Lists[l] {
			if !full[h] {
				full[h] = true
				order = append(order, h)
			}
		}
	}
	sub := map[string]bool{}
	for _, h := range data.Subdomains() {
		sub[h] = true
		full[h] = true
	}
	protected := map[string]bool{}
	for _, p := range s.Protected {
		protected[p] = true
	}
	var out []string
	seen := map[string]bool{}
	add := func(raw string) {
		h, ok := lookup.NormalizeHost(raw)
		if ok && full[h] && !seen[h] && !protected[h] && len(out) < limit {
			seen[h] = true
			out = append(out, h)
		}
	}
	counts := []int{}
	step := func() { counts = append(counts, len(out)) }
	for _, h := range data.Core() {
		add(h)
	}
	step()
	for _, h := range hostsNames(os.Args[2]) {
		add(h)
	}
	step()
	inOne := hostsNames(os.Args[1])
	for _, h := range inOne {
		if !sub[h] {
			add(h)
		}
	}
	step()
	for _, h := range inOne {
		if sub[h] && !oneCustomer(h) {
			if r := ix.Resolve(h); r.Company != nil && !r.Company.Fallback {
				add(h)
			}
		}
	}
	step()
	for _, h := range order { // the rest of our own lists, while there's room
		add(h)
	}
	step()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	fmt.Fprintf(z, "# The compact list for `privatize block`: %d names, written by tools/compactlist. Lists %s.\n", len(out), s.ListVersion)
	fmt.Fprintf(z, "# Sources: the Privatize lists (CC BY 3.0, includes AdAway), AdAway default hosts (CC BY 3.0), 1Hosts Lite (MPL-2.0).\n")
	fmt.Fprintln(z, strings.Join(out, "\n"))
	check(z.Close())
	dst := filepath.Join("internal", "data", "compact.txt.gz")
	check(os.WriteFile(dst, b.Bytes(), 0o644))
	fmt.Printf("%s: %d names (core %d, +AdAway %d, +both lists %d, +companies %d, +rest %d)\n", dst, len(out),
		counts[0], counts[1]-counts[0], counts[2]-counts[1], counts[3]-counts[2], counts[4]-counts[3])
}

// oneCustomer is an address made for one customer or one device: a first label with four or more digits, or a
// long run of letters and digits.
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

func hostsNames(path string) []string {
	f, err := os.Open(path)
	check(err)
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		fields := strings.Fields(line)
		out = append(out, strings.ToLower(fields[len(fields)-1]))
	}
	check(sc.Err())
	return out
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "compactlist:", err)
		os.Exit(1)
	}
}
