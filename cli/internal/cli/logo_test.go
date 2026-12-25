package cli

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

var ansi = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]|\r")

func TestLogo(t *testing.T) {
	rows := logoRows("PRIVATIZE")
	for r := 1; r < 4; r++ {
		if len(rows[r]) != len(rows[0]) {
			t.Fatalf("row %d is %d wide, row 0 is %d", r, len(rows[r]), len(rows[0]))
		}
	}
	// Every upright is two columns wide with a gap before the next letter, and the cut runs through the whole word.
	for _, c := range rows[2] {
		if c != '_' && c != ' ' {
			t.Errorf("row under the cut has %q", c)
		}
	}
	if len(swirlRows()[3]) == 0 || visibleLen(swirlRows()[0]) != visibleLen(swirlRows()[3]) {
		t.Errorf("swirl rows: %q", swirlRows())
	}
	// Without colour (a pipe, NO_COLOR) there's no wordmark and no card, and the box names Privatize as before.
	a, out, _ := newApp(t, "")
	if h := strings.Join(a.homeHeader(homeState{}), "\n"); out.String() != "" || !strings.Contains(h, "Privatize") || strings.Contains(h, "├") {
		t.Errorf("plain box:\n%s", h)
	}
	// With colour and PRIVATIZE_NO_MOTION: the card, with the wordmark drawn once inside it, still, then the plan
	// and version, and a line the menu sits under.
	t.Setenv("PRIVATIZE_NO_MOTION", "1")
	a, out, _ = newApp(t, "")
	a.Color, a.OutIsTTY, a.Width = true, true, 100
	h := strings.Join(a.homeHeader(homeState{plan: "Free"}), "\n")
	top := ansi.ReplaceAllString(out.String(), "")
	if strings.Contains(out.String(), "\x1b[4A") || strings.Contains(out.String(), "38;5;157m") {
		t.Errorf("still logo moves or has the light on it: %q", out.String())
	}
	if !strings.Contains(top, "╭") || !regexp.MustCompile("[\u2801-\u28ff]").MatchString(top) || !strings.Contains(top, "▐█▙▄▄▟█▘") {
		t.Errorf("card top:\n%s", top)
	}
	if !strings.Contains(h, "Free plan · "+Version) || !strings.Contains(h, "├") || a.card != 78 {
		t.Errorf("card status:\n%s (card %d)", h, a.card)
	}
	for _, l := range strings.Split(strings.TrimSpace(top+ansi.ReplaceAllString(h, "")), "\n") {
		if w := utf8.RuneCountInString("  " + strings.TrimSpace(l)); w != 84 {
			t.Errorf("card line %d wide, not 84: %q", w, l)
		}
	}
	first := len(out.String())
	a.homeHeader(homeState{plan: "Free"})
	if again := out.String()[first:]; strings.Contains(again, "▐█▙") || !strings.Contains(again, "Privatize") {
		t.Errorf("the second card should name Privatize small: %q", again)
	}
	// Narrower: the swirl goes first, then the wordmark; every line still fits.
	for width, want := range map[int][2]bool{80: {true, true}, 70: {false, true}, 60: {false, false}} {
		a, out, _ = newApp(t, "")
		a.Color, a.OutIsTTY, a.Width = true, true, width
		h = strings.Join(a.homeHeader(homeState{plan: "Free"}), "\n")
		top = ansi.ReplaceAllString(out.String(), "")
		if got := [2]bool{regexp.MustCompile("[\u2801-\u28ff]").MatchString(top), strings.Contains(top, "▐█▙▄▄▟█▘")}; got != want {
			t.Errorf("%d columns: swirl and word %v, want %v:\n%s", width, got, want, top)
		}
		for _, l := range strings.Split(top+ansi.ReplaceAllString(h, ""), "\n") {
			if w := utf8.RuneCountInString(l); w > width || strings.Contains(l, "…") {
				t.Errorf("%d columns: line %d wide: %q", width, w, l)
			}
		}
	}
	// Too narrow for the card: the box, which names Privatize itself.
	a, out, _ = newApp(t, "")
	a.Color, a.OutIsTTY, a.Width = true, true, 50
	h = strings.Join(a.homeHeader(homeState{plan: "Free"}), "\n")
	if strings.Contains(h, "├") || out.String() != "" || !strings.Contains(h, "Privatize") {
		t.Errorf("narrow:\n%s\n%s", out.String(), h)
	}
}
