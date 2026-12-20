package privatize_test

// Integration test against a running API (the local dev server by default). Uses the public demo key: 10 requests
// a minute, so this file makes 6 counted calls. Run: PRIVATIZE_INTEGRATION=1 go test -run Integration -v .

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	privatize "github.com/theokayco/privatize/libraries/go"
	"github.com/theokayco/privatize/libraries/go/offline"
)

const demoKey = "pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01"
const listedLink = "https://1-apple.com.tw/login" // on the scam feed in the local data

func integrationClient(t *testing.T) (*privatize.Client, string) {
	if os.Getenv("PRIVATIZE_INTEGRATION") != "1" {
		t.Skip("set PRIVATIZE_INTEGRATION=1")
	}
	base := os.Getenv("PRIVATIZE_API_BASE")
	if base == "" {
		base = "http://localhost:8917"
	}
	key := os.Getenv("PRIVATIZE_API_KEY")
	if key == "" {
		key = demoKey
	}
	c, err := privatize.NewClient(key, privatize.WithBaseURL(base), privatize.WithMaxRetries(3))
	if err != nil {
		t.Fatal(err)
	}
	return c, base
}

func TestIntegrationLookupAndOffline(t *testing.T) {
	c, _ := integrationClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	d, err := c.LookupDomain(ctx, "graph.facebook.com")
	if err != nil {
		t.Fatal(err)
	}
	if d.Company.Name != "Meta" || d.Company.RoleLabel != "Social network" || d.ListVersion == "" || d.UpdatedAt == "" || d.Sources == nil {
		t.Fatalf("%+v", d)
	}
	if !strings.HasPrefix(d.Response.RequestID, "req_") || d.Response.RateLimit == nil {
		t.Fatalf("response %+v", d.Response)
	}
	snap := "../../lists/dist/snapshot/privatize-snapshot.json.gz"
	if _, err := os.Stat(snap); err == nil {
		l, err := offline.Load(snap)
		if err != nil {
			t.Fatal(err)
		}
		if l.ListVersion == d.ListVersion {
			o, _ := l.LookupDomain("graph.facebook.com")
			if o.Host != d.Host || o.DataCollector != d.DataCollector || o.Kind != d.Kind || !reflect.DeepEqual(o.Lists, d.Lists) ||
				!reflect.DeepEqual(o.Match, d.Match) || !reflect.DeepEqual(o.Company, d.Company) {
				t.Fatalf("offline %+v\nonline %+v", o, d)
			}
		}
	}
}

func TestIntegrationCompanies(t *testing.T) {
	c, _ := integrationClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	meta, err := c.GetCompany(ctx, "meta")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range meta.Domains {
		found = found || d == "graph.facebook.com"
	}
	if meta.Object != "company" || !found {
		t.Fatalf("%+v", meta)
	}
	page, err := c.ListCompanies(ctx, &privatize.ListCompaniesParams{Limit: 2})
	if err != nil || len(page.Data) != 2 {
		t.Fatalf("%+v %v", page, err)
	}
}

func TestIntegrationPrivateMatchesPlain(t *testing.T) {
	c, _ := integrationClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	plain, err := c.CheckLink(ctx, listedLink)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := c.CheckLinkPrivately(ctx, listedLink)
	if err != nil {
		t.Fatal(err)
	}
	if plain.Verdict != "listed" || priv.Host != plain.Host || priv.Verdict != plain.Verdict || !reflect.DeepEqual(priv.Match, plain.Match) ||
		priv.ListVersion != plain.ListVersion {
		t.Fatalf("plain %+v\nprivate %+v", plain, priv)
	}
}

func TestIntegrationErrors(t *testing.T) {
	c, base := integrationClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	bad, _ := privatize.NewClient("pvz_live_sk_not_a_real_key", privatize.WithBaseURL(base), privatize.WithMaxRetries(0))
	_, err := bad.LookupDomain(ctx, "example.org")
	var e *privatize.Error
	if !errors.As(err, &e) || !e.IsInvalidKey() || !strings.HasPrefix(e.RequestID, "req_") || !strings.HasSuffix(e.DocURL, "errors#invalid_key") {
		t.Fatalf("%+v", err)
	}
	if _, err := c.LookupDomains(ctx, []string{"example.org"}, nil); err != nil {
		if !errors.As(err, &e) || e.Status != 403 {
			t.Fatalf("the demo key can't batch: %v", err)
		}
	}
}
