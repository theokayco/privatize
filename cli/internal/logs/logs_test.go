package logs

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func readFixture(t *testing.T, name string) (Stats, []Event) {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "..", "testdata", "logs", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var evs []Event
	st, err := Read(f, "", time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local), func(e Event) { evs = append(evs, e) })
	if err != nil {
		t.Fatal(err)
	}
	return st, evs
}

func TestFormats(t *testing.T) {
	cases := []struct {
		file    string
		format  Format
		events  int
		first   string
		client  string
		hasTime bool
	}{
		{"pihole.log", Dnsmasq, 5, "graph.facebook.com", "192.168.1.20", true},
		{"router-syslog.log", Dnsmasq, 3, "t.appsflyer.com", "10.0.0.12", true},
		{"querylog.json", AdGuard, 3, "graph.facebook.com", "192.168.1.20", true},
		{"named-query.log", BIND, 3, "graph.facebook.com", "192.168.1.20", true},
		{"unbound.log", Unbound, 3, "graph.facebook.com.", "192.168.1.20", true},
		{"plain.txt", Plain, 4, "graph.facebook.com", "", false},
		{"pihole-v6.csv", CSV, 3, "graph.facebook.com", "192.168.1.20", true},
		{"notes.txt", Text, 4, "logs.roku.com", "", false},
	}
	for _, c := range cases {
		st, evs := readFixture(t, c.file)
		if st.Format != c.format {
			t.Errorf("%s: detected %s, want %s", c.file, st.Format, c.format)
			continue
		}
		if len(evs) != c.events {
			t.Errorf("%s: %d events, want %d: %+v", c.file, len(evs), c.events, evs)
			continue
		}
		if evs[0].Host != c.first || evs[0].Client != c.client || evs[0].Time.IsZero() == c.hasTime {
			t.Errorf("%s: first event %+v", c.file, evs[0])
		}
	}
}

func TestTimes(t *testing.T) {
	_, evs := readFixture(t, "pihole.log")
	if got := evs[0].Time; got.Year() != 2026 || got.Month() != 12 || got.Day() != 20 || got.Hour() != 8 {
		t.Fatalf("syslog time: %v", got)
	}
	_, evs = readFixture(t, "named-query.log")
	if evs[0].Time.Minute() != 1 || evs[0].Time.Second() != 2 {
		t.Fatalf("bind time: %v", evs[0].Time)
	}
	_, evs = readFixture(t, "unbound.log")
	if evs[0].Time.Unix() != 1797753662 {
		t.Fatalf("unbound time: %v", evs[0].Time)
	}
	// A syslog line from late December read in early January belongs to last year.
	p := NewParser(Dnsmasq, time.Date(2027, 1, 2, 0, 0, 0, 0, time.Local))
	if e := p.Line("Dec 31 23:59:59 dnsmasq[1]: query[A] a.example from 1.2.3.4"); e[0].Time.Year() != 2026 {
		t.Fatalf("year roll: %v", e[0].Time)
	}
}

func TestSince(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	for in, want := range map[string]time.Time{
		"24h": now.Add(-24 * time.Hour), "7d": now.AddDate(0, 0, -7), "2w": now.AddDate(0, 0, -14), "90m": now.Add(-90 * time.Minute),
	} {
		got, err := ParseSince(in, now)
		if err != nil || !got.Equal(want) {
			t.Errorf("%s: %v %v", in, got, err)
		}
	}
	if _, err := ParseSince("yesterday-ish", now); err == nil {
		t.Error("want an error")
	}
	if got, _ := ParseSince("2026-12-01", now); got.Day() != 1 {
		t.Error(got)
	}
}

func TestGzip(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", "testdata", "logs", "pihole.log.1.gz"))
	if err != nil {
		t.Skip("no gzip fixture")
	}
	defer f.Close()
	n := 0
	st, err := Read(f, "", time.Now(), func(Event) { n++ })
	if err != nil || st.Format != Dnsmasq || n != 5 {
		t.Fatalf("%v %v %d", err, st.Format, n)
	}
}
