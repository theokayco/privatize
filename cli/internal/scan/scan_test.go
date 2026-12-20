package scan

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/lookup"
)

func summary(t *testing.T, opt Options, files ...string) Summary {
	t.Helper()
	s, err := data.ParseGzip(data.EmbeddedGzip())
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range files {
		paths = append(paths, filepath.Join("..", "..", "testdata", f))
	}
	in, closeAll, err := Files(paths)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	if opt.Now.IsZero() {
		opt.Now = time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local)
	}
	sc := New(lookup.FromSnapshot(s), opt)
	if err := sc.ReadAll(in); err != nil {
		t.Fatal(err)
	}
	return sc.Summary()
}

func TestScanPihole(t *testing.T) {
	s := summary(t, Options{}, "logs/pihole.log")
	// graph.facebook.com x2, googleads.g.doubleclick.net, logs.roku.com; wikipedia is ordinary
	if s.Lookups != 5 || s.TrackingRequests != 4 || s.DataCollectors != 3 {
		t.Fatalf("%+v", s)
	}
	if s.Companies[0].Name != "Meta" || s.Companies[0].TrackingRequests != 2 || s.Companies[0].Devices[0] != "192.168.1.20" {
		t.Fatalf("%+v", s.Companies[0])
	}
	if len(s.Devices) != 3 || s.From == nil || s.To == nil || s.Files[0].Format != "dnsmasq" {
		t.Fatalf("%+v", s)
	}
}

func TestFilters(t *testing.T) {
	s := summary(t, Options{Devices: []string{"192.168.1.40"}}, "logs/pihole.log")
	if s.Lookups != 1 || s.Companies[0].Name != "roku.com" || s.Companies[0].ID != nil {
		t.Fatalf("%+v", s)
	}
	since := time.Date(2026, 12, 20, 8, 1, 5, 0, time.Local)
	s = summary(t, Options{Since: since}, "logs/pihole.log")
	if s.Lookups != 2 {
		t.Fatalf("since: %d lookups", s.Lookups)
	}
	s = summary(t, Options{Top: 1}, "logs/pihole.log", "logs/querylog.json")
	if len(s.Companies) != 1 || s.DataCollectors != 4 || len(s.Files) != 2 {
		t.Fatalf("top: %+v", s)
	}
}

func TestSampleHousehold(t *testing.T) {
	if _, err := os.Stat(filepath.Join("..", "..", "testdata", "samples", "pihole.log")); err != nil {
		t.Skip("no sample")
	}
	s := summary(t, Options{}, "samples/pihole.log")
	if len(s.Devices) != 4 || s.DataCollectors < 15 || s.TrackingRequests < 1000 {
		t.Fatalf("%d devices, %d collectors, %d requests", len(s.Devices), s.DataCollectors, s.TrackingRequests)
	}
	names := map[string]bool{}
	for _, c := range s.Companies {
		names[c.Name] = true
	}
	for _, want := range []string{"Meta", "Google Ads", "TikTok", "AppsFlyer", "Amazon Ads", "roku.com"} {
		if !names[want] {
			t.Errorf("missing %s", want)
		}
	}
}
