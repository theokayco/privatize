// Command subhosts writes internal/data/subdomains.txt.gz: the addresses under our data-collector domains, spelled
// out one by one, for `privatize block`.
//
//	go run ./tools/subhosts <1Hosts Lite hosts.txt>
//
// Our data-collectors list means "this domain and everything under it", which a DNS blocker understands. A hosts file
// doesn't: it blocks only the exact address written in it, so taboola.com blocked left us-cds.taboola.com open. 1Hosts
// Lite (https://github.com/badmojr/1Hosts, MPL-2.0) lists the addresses trackers really use. We keep only the ones under
// a domain our list already blocks, so this changes nothing about what Privatize blocks, only how much of it a hosts
// file can enforce. The output stays under MPL-2.0, with 1Hosts credited in its header.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/lookup"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./tools/subhosts <1Hosts Lite hosts.txt>")
		os.Exit(2)
	}
	s, err := data.ParseGzip(data.EmbeddedGzip())
	check(err)
	wild, listed := map[string]bool{}, map[string]bool{}
	for _, h := range s.Lists["data-collectors"] {
		wild[h], listed[h] = true, true
	}
	for _, h := range s.Lists["data-collectors-exact"] {
		listed[h] = true
	}
	protected := map[string]bool{}
	for _, p := range s.Protected {
		protected[p] = true
	}
	f, err := os.Open(os.Args[1])
	check(err)
	defer f.Close()
	modified := ""
	seen := map[string]bool{}
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if m, ok := strings.CutPrefix(line, "# Last modified:"); ok {
			modified = strings.TrimSpace(m)
		}
		if line == "" || line[0] == '#' {
			continue
		}
		fields := strings.Fields(line)
		h, ok := lookup.NormalizeHost(fields[len(fields)-1])
		if !ok || seen[h] || listed[h] || lookup.IsIP(h) {
			continue
		}
		under, safe := false, true
		for _, suf := range lookup.Suffixes(h) {
			if protected[suf] {
				safe = false
			}
			if suf != h && wild[suf] {
				under = true
			}
		}
		if under && safe {
			seen[h] = true
			out = append(out, h)
		}
	}
	check(sc.Err())
	sort.Strings(out)
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	fmt.Fprintf(z, "# Addresses under Privatize's data-collector domains, spelled out for a hosts file.\n")
	fmt.Fprintf(z, "# source: 1Hosts (Lite) by badmojr, https://github.com/badmojr/1Hosts, last modified %s\n", modified)
	fmt.Fprintf(z, "# license: MPL-2.0, https://mozilla.org/MPL/2.0/ (kept from 1Hosts)\n")
	fmt.Fprintf(z, "# built: %s, %d addresses\n", time.Now().UTC().Format(time.RFC3339), len(out))
	fmt.Fprintln(z, strings.Join(out, "\n"))
	check(z.Close())
	dst := filepath.Join("internal", "data", "subdomains.txt.gz")
	check(os.WriteFile(dst, b.Bytes(), 0o644))
	fmt.Printf("%s: %d addresses (%d KB)\n", dst, len(out), b.Len()/1024)
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
