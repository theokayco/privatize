package cli

import (
	"strings"
	"testing"
)

func TestLogo(t *testing.T) {
	rows := logoRows("PRIVATIZE")
	for r := 1; r < 3; r++ {
		if len(rows[r]) != len(rows[0]) {
			t.Fatalf("row %d is %d wide, row 0 is %d", r, len(rows[r]), len(rows[0]))
		}
	}
	// Without colour (a pipe, NO_COLOR) there's no wordmark, and the box names Privatize as before.
	a, out, _ := newApp(t, "")
	if a.showLogo() || out.String() != "" {
		t.Errorf("wordmark without colour: %q", out.String())
	}
	if h := strings.Join(a.homeHeader(homeState{}), "\n"); !strings.Contains(h, "Privatize") {
		t.Errorf("box doesn't name Privatize:\n%s", h)
	}
	// With colour and PRIVATIZE_NO_MOTION, it's drawn once, still, and the box under it gives the version.
	t.Setenv("PRIVATIZE_NO_MOTION", "1")
	a, out, _ = newApp(t, "")
	a.Color, a.OutIsTTY, a.Width = true, true, 100
	h := strings.Join(a.homeHeader(homeState{}), "\n")
	if !strings.Contains(out.String(), "◉") || strings.Contains(out.String(), "\x1b[3A") || !strings.Contains(h, "Version") {
		t.Errorf("still wordmark:\n%s\n%s", out.String(), h)
	}
	if a.showLogo() {
		t.Error("wordmark shown twice in one run")
	}
}
