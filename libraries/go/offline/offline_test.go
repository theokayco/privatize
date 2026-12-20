package offline

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	privatize "github.com/theokayco/privatize/libraries/go"
	"github.com/theokayco/privatize/libraries/go/internal/lookup"
)

const fixtures = "../../tools/fixtures/"
const realSnapshot = "../../../lists/dist/snapshot/privatize-snapshot.json.gz"

type parityCase struct {
	Input      string         `json:"input"`
	Result     map[string]any `json:"result"`
	Candidates []string       `json:"candidates"`
}

func mini(t *testing.T) *Lookup {
	t.Helper()
	l, err := Load(fixtures + "mini-snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// asResult turns a Domain into the reference's result shape: no object or stamp fields.
func asResult(t *testing.T, d *privatize.Domain) map[string]any {
	b, _ := json.Marshal(d)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"object", "list_version", "updated_at", "sources", "error"} {
		delete(m, k)
	}
	return m
}

// normalise maps the reference's nulls onto Go's "" for a company's id, parent and risk.
func normalise(m map[string]any) map[string]any {
	if c, ok := m["company"].(map[string]any); ok {
		for _, k := range []string{"id", "parent", "risk"} {
			if c[k] == nil {
				c[k] = ""
			}
		}
	}
	return m
}

func check(t *testing.T, l *Lookup, cases []parityCase) {
	t.Helper()
	for _, c := range cases {
		d, err := l.LookupDomain(c.Input)
		if c.Result["error"] != nil {
			var pe *privatize.Error
			if !errors.As(err, &pe) || pe.Code != "invalid_host" {
				t.Errorf("%q: want invalid_host, got %v %v", c.Input, d, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.Input, err)
			continue
		}
		got, want := normalise(asResult(t, d)), normalise(c.Result)
		if !reflect.DeepEqual(got, want) {
			g, _ := json.Marshal(got)
			w, _ := json.Marshal(want)
			t.Errorf("%q:\n got  %s\n want %s", c.Input, g, w)
		}
	}
}

func TestPunycode(t *testing.T) {
	for in, want := range map[string]string{"bücher.de": "xn--bcher-kva.de", "münchen.de": "xn--mnchen-3ya.de", "例え.jp": "xn--r8jz45g.jp"} {
		if got, ok := lookup.NormalizeHost(in); !ok || got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
}

func TestAnswersLikeTheAPI(t *testing.T) {
	l := mini(t)
	d, err := l.LookupDomain("graph.facebook.com")
	if err != nil {
		t.Fatal(err)
	}
	if d.Object != "domain" || d.Company.Name != "Meta" || d.Company.RoleLabel != "Social network" || d.ListVersion != "2026-12-14" || len(d.Sources) != 1 {
		t.Fatalf("unexpected %+v", d)
	}
	b, err := l.LookupDomains([]string{"doubleclick.net", "DoubleClick.net", "bad host"})
	if err != nil || b.Count != 2 || b.Data[1].Error != "invalid_host" || b.Data[1].Host != "bad host" {
		t.Fatalf("batch: %+v %v", b, err)
	}
}

func TestParityMini(t *testing.T) {
	raw, err := os.ReadFile(fixtures + "parity-mini.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []parityCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	check(t, mini(t), cases)
	for _, c := range cases {
		if got := lookup.LinkCandidates(c.Input); !reflect.DeepEqual(got, c.Candidates) {
			t.Errorf("candidates %q: got %v, want %v", c.Input, got, c.Candidates)
		}
	}
}

func TestParityReal(t *testing.T) {
	if _, err := os.Stat(realSnapshot); err != nil {
		t.Skip("lists/dist snapshot not here")
	}
	l, err := Load(realSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(fixtures + "parity-real.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, _ := gzip.NewReader(f)
	var exp struct {
		ListVersion string       `json:"list_version"`
		Cases       []parityCase `json:"cases"`
	}
	if err := json.NewDecoder(zr).Decode(&exp); err != nil {
		t.Fatal(err)
	}
	if exp.ListVersion != l.ListVersion {
		t.Skip("parity file is for another list version: run tools/make-parity.mjs")
	}
	check(t, l, exp.Cases)
}

func TestLoadGzipAndDownload(t *testing.T) {
	raw, _ := os.ReadFile(fixtures + "mini-snapshot.json")
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write(raw)
	zw.Close()
	if l, err := LoadBytes(gz.Bytes()); err != nil || l.Companies() != 3 {
		t.Fatalf("gzip: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/snapshot" {
			w.WriteHeader(404)
			return
		}
		w.Write(gz.Bytes())
	}))
	defer srv.Close()
	save := filepath.Join(t.TempDir(), "s.json.gz")
	b, err := Download(context.Background(), DownloadOptions{BaseURL: srv.URL, SaveTo: save})
	if err != nil {
		t.Fatal(err)
	}
	l, err := LoadBytes(b)
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := l.LookupDomain("api.stripe.com"); d.Kind != "service" {
		t.Fatalf("got %s", d.Kind)
	}
	if _, err := Load(save); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadBytes([]byte(`{"nope":1}`)); err == nil {
		t.Fatal("want invalid_snapshot")
	}
}
