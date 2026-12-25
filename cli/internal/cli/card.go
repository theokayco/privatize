package cli

import (
	"fmt"
	"strings"
)

// The menu screen in a colour terminal is one card, like an app window: the logo, a status row, a line, and the
// menu inside it with a lit bar on the chosen row. Narrower than cardMin columns, it's the box as before. The
// swirl, then the wordmark, make room in a narrow card.
const cardMin = 58

func (a *App) cardFits() bool {
	w := a.termWidth()
	return a.Color && (w == 0 || w >= cardMin)
}

var cardEdge = fmt.Sprintf("\x1b[38;5;%dm", lineGreen)

// cardHeader is the top of the card down to the line the menu sits under. Each row is a left part and a right
// part pushed to the far side. It sets a.card, which the menu uses to draw its rows inside.
func (a *App) cardHeader(rows [][2]string) []string {
	w := a.termWidth()
	if w == 0 {
		w = 84
	}
	inner := min(78, max(cardMin-6, w-6))
	a.card = inner
	row := func(l string) string {
		if visibleLen(l) > inner {
			l = truncate(l, inner)
		}
		return "  " + cardEdge + "│\x1b[0m " + l + strings.Repeat(" ", max(0, inner-visibleLen(l))) + " " + cardEdge + "│\x1b[0m"
	}
	fmt.Fprintln(a.Out)
	fmt.Fprintln(a.Out, "  "+cardEdge+"╭"+strings.Repeat("─", inner+2)+"╮\x1b[0m")
	fmt.Fprintln(a.Out, row(""))
	word, both := logoWidth()
	if !a.logoShown && inner >= word+3 {
		a.logoShown = true
		a.animateLogo(inner >= both+2, func(l string) string { return row("  " + l) })
	} else {
		fmt.Fprintln(a.Out, row("  "+a.accent("◉")+" "+a.bold("Privatize")))
	}
	out := []string{row("")}
	for _, r := range rows {
		gap := max(2, inner-2-visibleLen(r[0])-visibleLen(r[1]))
		if r[1] == "" {
			gap = 0
		}
		out = append(out, row("  "+r[0]+strings.Repeat(" ", gap)+r[1]))
	}
	return append(out, row(""), "  "+cardEdge+"├"+strings.Repeat("─", inner+2)+"┤\x1b[0m")
}

// cardRow puts a menu row inside the card.
func (a *App) cardRow(l string) string {
	inner := a.card
	if visibleLen(l) > inner+1 {
		l = truncate(l, inner+1)
	}
	return "  " + cardEdge + "│\x1b[0m" + l + strings.Repeat(" ", max(0, inner+1-visibleLen(l))) + " " + cardEdge + "│\x1b[0m"
}

func (a *App) cardBottom() string {
	return "  " + cardEdge + "╰" + strings.Repeat("─", a.card+2) + "╯\x1b[0m"
}

// barLine is a menu row in the card: number, label and what it does, on a lit bar when chosen.
func (a *App) barLine(i int, it homeItem, selected bool, width int) string {
	label := fmt.Sprintf("%-18s", it.label)
	about := it.about
	room := width - 2 - 26 - 2
	if room < 12 {
		about = ""
	} else if len([]rune(about)) > room {
		about = string([]rune(about)[:room-1]) + "…"
	}
	if selected {
		body := fmt.Sprintf(" %d  %s  %s", i+1, "\x1b[1;97m"+label+"\x1b[22;38;5;151m", about)
		pad := max(0, width-2-visibleLen(body))
		return a.accent("▌") + "\x1b[48;5;236m" + body + strings.Repeat(" ", pad) + "\x1b[0m"
	}
	return " " + a.dim(fmt.Sprintf(" %d", i+1)) + "  " + label + "  " + a.dim(about)
}

// planVersion is "Free plan · 1.7.0", with Pro in the accent colour.
func (a *App) planVersion(st homeState) string {
	if st.pro {
		return a.accent("Pro") + a.dim(" · "+Version)
	}
	if st.plan == "Disconnected" {
		return a.dim("Disconnected: sign in again · " + Version)
	}
	return a.dim(st.plan + " plan · " + Version)
}
