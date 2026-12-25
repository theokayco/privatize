package data

import (
	"strings"
	"testing"

	"github.com/theokayco/privatize/cli/internal/lookup"
)

// Every data collector in the company map is on a list, known, or left out for a reason. A new one that's none of
// these fails here, so somebody decides.
func TestCompanyMapIsCovered(t *testing.T) {
	s, _, err := Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	covered := map[string]bool{}
	for _, l := range [][]string{s.Lists["data-collectors"], KnownDomains()} {
		for _, d := range l {
			covered[d] = true
		}
	}
	exact := map[string]bool{}
	for _, h := range s.Lists["data-collectors-exact"] {
		exact[h] = true
	}
	leftOut := map[string]bool{"hubspot.com": true, "klaviyo.com": true, "optimizely.com": true, "ls-apple.com": true}
	ours := map[string]bool{}
	for _, c := range s.Companies {
		if !c.DataCollector {
			continue
		}
	next:
		for _, d := range c.Domains {
			ours[d] = true
			for _, x := range lookup.Suffixes(d) {
				if covered[x] {
					continue next
				}
			}
			if !exact[d] && !leftOut[d] && !strings.HasSuffix(d, ".apple.com") && !strings.HasSuffix(d, ".icloud.com") {
				t.Errorf("%s (%s) isn't blocked", d, c.Name)
			}
		}
	}
	for _, d := range KnownDomains() {
		if !ours[d] {
			t.Errorf("%s isn't a data collector in the company map", d)
		}
	}
}
