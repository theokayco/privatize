package audit

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/lookup"
)

func run(t *testing.T, dir string) *Report {
	t.Helper()
	s, err := data.ParseGzip(data.EmbeddedGzip())
	if err != nil {
		t.Fatal(err)
	}
	m, err := data.SDKs()
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(filepath.Join("..", "..", "testdata", "audit", dir), lookup.FromSnapshot(s), m)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func ids(rep *Report) (found, maybe []string) {
	for _, s := range rep.SDKs {
		if s.Certainty == "found" {
			found = append(found, s.SDK)
		} else {
			maybe = append(maybe, s.SDK)
		}
	}
	sort.Strings(found)
	sort.Strings(maybe)
	return
}

func TestProjects(t *testing.T) {
	cases := map[string]struct{ found, maybe string }{
		"node":    {"amplitude appsflyer hotjar mixpanel posthog sentry", "firebase-analytics"},
		"ios":     {"braze firebase-analytics kochava meta-sdk mixpanel sentry", ""},
		"android": {"applovin appsflyer firebase-analytics kochava meta-sdk onesignal unity-ads", ""},
		"python":  {"amplitude mixpanel new-relic posthog sentry", ""},
		"flutter": {"appsflyer meta-sdk", ""},
	}
	for dir, want := range cases {
		rep := run(t, dir)
		found, maybe := ids(rep)
		if strings.Join(found, " ") != want.found || strings.Join(maybe, " ") != want.maybe {
			t.Errorf("%s: found %v, may include %v; want %q / %q", dir, found, maybe, want.found, want.maybe)
		}
	}
}

func TestFirebaseSwiftPMIsMaybeButPodIsFound(t *testing.T) {
	rep := run(t, "ios")
	for _, s := range rep.SDKs {
		if s.SDK == "firebase-analytics" {
			if s.Certainty != "found" || len(s.FoundIn) < 2 {
				t.Fatalf("%+v", s)
			}
		}
	}
}

func TestHintsAndLabels(t *testing.T) {
	rep := run(t, "flutter")
	for _, s := range rep.SDKs {
		if s.Hints == nil || len(s.Hints.AppleTypes) == 0 {
			t.Fatalf("no hints for %s", s.SDK)
		}
	}
	if !rep.AppleLabel.Flag || len(rep.AppleLabel.DataTypes) == 0 || len(rep.GoogleDataSafety.DataTypes) == 0 {
		t.Fatalf("%+v %+v", rep.AppleLabel, rep.GoogleDataSafety)
	}
	if rep.DataCollectors != 2 {
		t.Fatalf("data collectors %d", rep.DataCollectors)
	}
}

func TestHostsInSource(t *testing.T) {
	rep := run(t, "web")
	var hosts []string
	for _, h := range rep.Hosts {
		hosts = append(hosts, h.Host+"="+h.Company)
	}
	got := strings.Join(hosts, " ")
	for _, want := range []string{"www.googletagmanager.com=Google Analytics", "connect.facebook.net=Meta", "api.mixpanel.com=Mixpanel"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if strings.Contains(got, "hotjar") || strings.Contains(got, "stripe") || strings.Contains(got, "wikipedia") {
		t.Errorf("should skip node_modules, services and unlisted: %s", got)
	}
	if rep.Hosts[0].Where[0] == "" {
		t.Error("no file:line")
	}
}
