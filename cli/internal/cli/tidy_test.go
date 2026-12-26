package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestTidy(t *testing.T) {
	var b bytes.Buffer
	w := &tidy{w: &b, width: func() int { return 40 }}
	long := "It keeps your totals and the names of data collectors, never the sites you visit, and nothing is sent anywhere."
	for _, in := range []string{long, "  ● " + long, "  privatize live    " + long, "\x1b[2m" + long + "\x1b[0m", "see https://privatize.net/connect#ABCD-EFGH-and-a-very-long-address-with-no-space " + long} {
		b.Reset()
		if n, err := w.Write([]byte(in + "\nshort\n")); n != len(in)+7 || err != nil {
			t.Fatal(n, err)
		}
		out := b.String()
		for _, l := range strings.Split(out, "\n") {
			if visibleLen(l) > 40 && !strings.Contains(l, "https://") {
				t.Errorf("too wide: %q", l)
			}
		}
		if got, want := strings.Join(strings.Fields(out), " "), strings.Join(strings.Fields(in+" short"), " "); got != want {
			t.Errorf("words changed:\n%s\n%s", got, want)
		}
	}
	b.Reset()
	w.Write([]byte("  ● " + long))
	if !strings.Contains(b.String(), "\n    ") {
		t.Errorf("not under its text:\n%s", b.String())
	}
	for _, in := range []string{"\x1b[2K" + long, "\r" + long, "\x1b[?25l", "| a | " + long + " |", strings.Repeat("x", 90)} { // drawing, tables and addresses stay as they are
		b.Reset()
		if w.Write([]byte(in)); b.String() != in {
			t.Errorf("changed %q to %q", in, b.String())
		}
	}
}

func TestTidyNamesTheProgram(t *testing.T) {
	var b bytes.Buffer
	w := &tidy{w: &b, width: func() int { return 200 }, self: `.\privatize.exe`}
	for in, want := range map[string]string{
		"Undo any time with: `privatize block off`":              "Undo any time with: `.\\privatize.exe block off`",
		"Need it? privatize allow x.com":                         "Need it? .\\privatize.exe allow x.com",
		"privatize block: there's no hosts file":                 "privatize block: there's no hosts file",
		"Counting goes on while privatize is closed.":            "Counting goes on while privatize is closed.",
		`C:\Users\sam\privatize.exe block on`:                    `C:\Users\sam\privatize.exe block on`,
		"What it collects: \x1b[1mprivatize company meta\x1b[0m": "What it collects: \x1b[1m.\\privatize.exe company meta\x1b[0m",
	} {
		b.Reset()
		if w.Write([]byte(in)); b.String() != want {
			t.Errorf("%q became %q", in, b.String())
		}
	}
	if tidyArgs([]string{"who", "x.com", "--json"}) || tidyArgs([]string{"block", "on", "--print"}) || !tidyArgs([]string{"block", "on"}) {
		t.Error("what's for a program stays as it is")
	}
}
