package lookup_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/lookup"
)

func index(t *testing.T) *lookup.Index {
	t.Helper()
	t.Setenv("PRIVATIZE_CONFIG_DIR", t.TempDir()) // use the built-in snapshot only
	s, err := data.ParseGzip(data.EmbeddedGzip())
	if err != nil {
		t.Fatal(err)
	}
	return lookup.FromSnapshot(s)
}

// The cases of lists/test/lookup.test.mjs.
func TestParityWithLookupMjs(t *testing.T) {
	ix := index(t)
	r := ix.Resolve("graph.facebook.com")
	if r.Company == nil || *r.Company.ID != "meta" || !r.DataCollector || r.Kind != "data_collector" {
		t.Fatalf("graph.facebook.com: %+v", r)
	}
	d := ix.Resolve("https://ad.doubleclick.net/x?y=1")
	if d.Host != "ad.doubleclick.net" || d.Company == nil || *d.Company.ID != "google-ads" {
		t.Fatalf("ad.doubleclick.net: %+v", d)
	}
	s := ix.Resolve("api.stripe.com")
	if s.Company == nil || *s.Company.ID != "stripe" || s.DataCollector || s.Kind != "service" {
		t.Fatalf("api.stripe.com: %+v", s)
	}
	if k := ix.Resolve("captive.apple.com").Kind; k != "protected" {
		t.Fatalf("captive.apple.com: %s", k)
	}
	u := ix.Resolve("example.org")
	if u.Kind != "unlisted" || u.Company != nil {
		t.Fatalf("example.org: %+v", u)
	}
}

func TestNormalizing(t *testing.T) {
	cases := map[string]string{
		"WWW.Example.COM.":           "www.example.com",
		"example.com:443/path":       "example.com",
		"not a host":                 "",
		"bücher.de":                  "xn--bcher-kva.de",
		"https://BÜCHER.de/x":        "xn--bcher-kva.de",
		"münchen.de":                 "xn--mnchen-3ya.de",
		"user@host.example.com:8080": "host.example.com",
		"*.ads.example.com":          "ads.example.com",
		"[::1]":                      "",
		"http://[::1]:80/":           "",
		"http://0x7f.0.0.1/":         "127.0.0.1",
		"http://1.2.3/":              "1.2.0.3",
		"http://999.1.1.1/":          "",
		"https://example.com:99999":  "",
		"  graph.facebook.com\t":     "graph.facebook.com",
		"a..b":                       "",
		"-bad.com":                   "",
		"_dmarc.example.com":         "_dmarc.example.com",
		"example.com?x=1#y":          "example.com",
		"":                           "",
	}
	for in, want := range cases {
		got, ok := lookup.NormalizeHost(in)
		if want == "" && ok {
			t.Errorf("NormalizeHost(%q) = %q, want no host", in, got)
		}
		if want != "" && got != want {
			t.Errorf("NormalizeHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRegistrableAndCandidates(t *testing.T) {
	ix := index(t)
	if r := lookup.Registrable("a.b.example.co.jp", ix.SharedEndings()); r != "example.co.jp" {
		t.Fatal(r)
	}
	if r := lookup.Registrable("me.github.io", ix.SharedEndings()); r != "me.github.io" {
		t.Fatal(r)
	}
	got := lookup.LinkCandidates("https://a.b.example.com/x")
	if !reflect.DeepEqual(got, []string{"a.b.example.com", "b.example.com", "example.com"}) {
		t.Fatal(got)
	}
	if got := lookup.Suffixes("localhost"); !reflect.DeepEqual(got, []string{"localhost"}) {
		t.Fatal(got)
	}
}

func TestFallbackCompanyAndIPs(t *testing.T) {
	ix := index(t)
	if r := ix.Resolve("192.168.1.1"); r.Kind != "unlisted" || len(r.Lists) != 0 {
		t.Fatalf("%+v", r)
	}
	r := ix.Resolve("0.clicks4me.fwh.is") // on the exact data-collector list, not in the company map
	if r.Kind != "data_collector" || r.Company == nil || r.Company.ID != nil || r.Company.Role != "other" || r.Match.Match != "exact" {
		t.Fatalf("%+v %+v", r, r.Company)
	}
	sub := ix.Resolve("x.0.clicks4me.fwh.is") // exact-only entries don't match subdomains
	if sub.Kind == "data_collector" && sub.Match != nil && sub.Match.Name == "0.clicks4me.fwh.is" {
		t.Fatalf("exact entry matched a subdomain: %+v", sub)
	}
}

func TestPunycodeRFC3492(t *testing.T) {
	// Samples from RFC 3492 section 7.1 (lower-cased).
	cases := map[string]string{
		"他们为什么不说中文": "ihqwcrb4cv8a8dqg056pqjye",
		"ひとつ屋根の下2":  "2-u9tlzr9756bt3uc0v",
		"bücher":    "bcher-kva",
	}
	for in, want := range cases {
		got, ok := lookup.NormalizeHost(in + ".example")
		if !ok || got != "xn--"+want+".example" {
			t.Errorf("%q: got %q want xn--%s.example", in, got, want)
		}
	}
}

func BenchmarkLoad(b *testing.B) {
	for i := 0; i < b.N; i++ {
		s, _ := data.ParseGzip(data.EmbeddedGzip())
		lookup.FromSnapshot(s)
	}
}

// TestGolden compares every answer with lookup.mjs's (testdata/lookup/golden.json, made by tools/golden).
func TestGolden(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "lookup", "golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		ListVersion string `json:"list_version"`
		MapVersion  string `json:"map_version"`
		Results     []struct {
			Input  string          `json:"input"`
			Answer json.RawMessage `json:"answer"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	ix := index(t)
	if ix.ListVersion != g.ListVersion || ix.MapVersion != g.MapVersion {
		t.Skipf("golden file is for list %s/%s, snapshot is %s/%s: run `make golden`", g.ListVersion, g.MapVersion, ix.ListVersion, ix.MapVersion)
	}
	for _, c := range g.Results {
		r := ix.Resolve(c.Input)
		var got, want any
		b, _ := json.Marshal(r)
		_ = json.Unmarshal(b, &got)
		_ = json.Unmarshal(c.Answer, &want)
		if r.Error != "" {
			got = map[string]any{"error": r.Error}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q:\n got  %s\n want %s", c.Input, b, c.Answer)
		}
	}
	if len(g.Results) < 100 {
		t.Fatalf("only %d golden answers", len(g.Results))
	}
}
