package report

import (
	"bytes"
	"encoding/csv"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/theokayco/privatize/cli/internal/lookup"
	"github.com/theokayco/privatize/cli/internal/scan"
)

func sample() scan.Summary {
	id, high := "meta", "high"
	from := time.Date(2026, 12, 20, 8, 0, 0, 0, time.Local)
	to := from.Add(3 * time.Hour)
	return scan.Summary{Object: "scan", Files: []scan.FileInfo{{Path: "/var/log/pihole.log", Label: "Pi-hole log"}}, Lookups: 1204,
		TrackingRequests: 412, DataCollectors: 2, Share: 0.342, From: &from, To: &to,
		Companies: []scan.CompanyRow{
			{Rank: 1, ID: &id, Name: "Meta", Role: "social", RoleLabel: "Social network", Risk: &high, TrackingRequests: 400, Share: 0.97,
				Devices: []string{"192.168.1.20"}, TopHosts: []scan.HostCount{{Host: "graph.facebook.com", Count: 400}},
				Does: "Can link what you do <elsewhere>.", TypicallyCollect: []string{"IP address"}},
			{Rank: 2, Name: `evil"<script>alert(1)</script>.example`, Role: "other", RoleLabel: "Data collector", TrackingRequests: 12, Share: 0.03},
		},
		Devices:     []scan.DeviceRow{{Device: "192.168.1.20", Lookups: 1204, TrackingRequests: 412, TopCompanies: []scan.NameCount{{Name: "Meta", Count: 400}}}},
		ListVersion: "2026-12-14", UpdatedAt: "2026-12-20T14:51:02Z", Sources: []lookup.Source{{Name: "AdAway default hosts", License: "CC BY 3.0"}}}
}

func TestHTML(t *testing.T) {
	var b bytes.Buffer
	if err := HTML(&b, sample(), Info{Version: "1.0.0", Generated: time.Now()}); err != nil {
		t.Fatal(err)
	}
	h := b.String()
	for _, want := range []string{"Name the companies your house talks to.", "412", "Social network", "high risk", "By device",
		"192.168.1.20", "2026-12-14", "AdAway default hosts (CC BY 3.0)", "What it does and what such services typically collect",
		"Nothing in this report left your computer."} {
		if !strings.Contains(h, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(h, "<script>") || strings.Contains(h, "<elsewhere>") {
		t.Error("names aren't escaped")
	}
	// Self-contained: nothing is loaded from outside (only one ordinary link to the app's site).
	if regexp.MustCompile(`(?i)<(script|link|img|iframe)\b|url\(|@import`).MatchString(h) {
		t.Error("the page loads something from outside")
	}
	if strings.Contains(strings.ToLower(h), "tracker") {
		t.Error(`say "data collectors", not trackers`)
	}
}

func TestCSV(t *testing.T) {
	var b bytes.Buffer
	if err := CSV(&b, sample()); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&b).ReadAll()
	if err != nil || len(rows) != 3 || rows[0][2] != "company" || rows[1][1] != "meta" || rows[1][7] != "400" || rows[1][11] != "2026-12-14" {
		t.Fatalf("%v %v", rows, err)
	}
}

func TestNumbers(t *testing.T) {
	if Number(1204) != "1,204" || Number(1234567) != "1,234,567" || Number(12) != "12" || Percent(0.342) != "34%" || Percent(0.001) != "<1%" {
		t.Fatal(Number(1204), Number(1234567), Percent(0.342), Percent(0.001))
	}
}
