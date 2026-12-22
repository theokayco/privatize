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
	for r := 1; r < 3; r++ {
		if len(rows[r]) != len(rows[0]) {
			t.Fatalf("row %d is %d wide, row 0 is %d", r, len(rows[r]), len(rows[0]))
		}
	}
	// Without colour (a pipe, NO_COLOR) there's no wordmark and no card, and the box names Privatize as before.
	a, out, _ := newApp(t, "")
	if a.showLogo() || out.String() != "" {
		t.Errorf("wordmark without colour: %q", out.String())
	}
	if h := strings.Join(a.homeHeader(homeState{}), "\n"); !strings.Contains(h, "Privatize") || strings.Contains(h, "├") {
		t.Errorf("plain box:\n%s", h)
	}
	// With colour and PRIVATIZE_NO_MOTION: the card, with the wordmark drawn once inside it, still, then the plan
	// and version, and a line the menu sits under.
	t.Setenv("PRIVATIZE_NO_MOTION", "1")
	a, out, _ = newApp(t, "")
	a.Color, a.OutIsTTY, a.Width = true, true, 100
	h := strings.Join(a.homeHeader(homeState{plan: "Free"}), "\n")
	top := ansi.ReplaceAllString(out.String(), "")
	if strings.Contains(out.String(), "\x1b[3A") || strings.Contains(out.String(), "153m") {
		t.Errorf("still logo moves or has the light on it: %q", out.String())
	}
	if !strings.Contains(top, "╭") || !strings.Contains(top, "⣠") || !strings.Contains(top, "┏━┓") {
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
	if a.showLogo() {
		t.Error("wordmark shown twice in one run")
	}
	// Too narrow for the card: the box, with the wordmark above it.
	a, out, _ = newApp(t, "")
	a.Color, a.OutIsTTY, a.Width = true, true, 50
	h = strings.Join(a.homeHeader(homeState{plan: "Free"}), "\n")
	if strings.Contains(h, "├") || !strings.Contains(ansi.ReplaceAllString(out.String(), ""), "┏━┓") || !strings.Contains(h, "Version") {
		t.Errorf("narrow:\n%s\n%s", out.String(), h)
	}
}
