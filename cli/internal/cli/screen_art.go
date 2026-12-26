package cli

import (
	"math"
	"strconv"
	"strings"
)

// The menu with artwork, for a terminal that shows our font: the panel on privatize.net, as it is there.

const (
	artH       = 24
	swirlTurns = 24 // the swirl looks the same after a quarter turn, which is these steps
)

var inkCream, inkLime = rgb{240, 228, 196}, rgb{196, 236, 112}

var frameArt = map[rune]string{'─': "frame-h", '│': "frame-v", '╭': "frame-tl", '╮': "frame-tr", '╰': "frame-bl", '╯': "frame-br"}

// draw puts a drawing's cells down, each in the colour col gives for its place.
func (c *canvas) draw(x, y int, key string, col func(i, j int) rgb) int {
	rows := artTable[key]
	for j, row := range rows {
		for i, r := range []rune(row) {
			if r != ' ' {
				c.put(x+i, y+j, r, col(i, j))
			}
		}
	}
	return x + len([]rune(rows[0]))
}

func one(col rgb) func(i, j int) rgb { return func(int, int) rgb { return col } }

func artWidth(s string) (w int) {
	for _, r := range s {
		rows := artTable[string(r)]
		if rows == nil {
			return 1 << 20
		}
		w += len([]rune(rows[0]))
	}
	return w
}

func artMenuWidth(fw int, items []homeItem) int {
	mw := max(27, fw*32/100)
	for _, it := range items {
		mw = max(mw, 7+len([]rune(it.label))+3)
	}
	return mw
}

func artFull(w, h int) int { return min(w-2, max(76, min(3*h-4, 100))) }

func (c *canvas) drawArt(a *App, st homeState, f screenFacts, items []homeItem, sel int, turn float64) {
	c.art = true
	w, h, n := c.w, c.h, len(items)
	fw := artFull(w, h)
	mid := min(h-11, max(19, 2*n+3))
	gap := min(2, (h-11-mid)/2)
	x0, y := (w-fw)/2, (h-11-mid-gap)/2
	end := x0 + fw

	// The swirl, a line, the name.
	c.draw(x0+2, y, "swirl-"+strconv.Itoa(f.spin%swirlTurns), func(i, j int) rgb {
		t := .5 + .5*math.Cos(math.Atan2((float64(j)-2)*2, float64(i)-5)-turn)
		return mix(rgb{112, 206, 118}, rgb{232, 255, 222}, t*t)
	})
	for i := range 5 {
		c.put(x0+15, y+i, '│', edgeLit)
	}
	c.draw(x0+18, y+1, "name", one(inkCream))
	c.text(x0+18, y+3, "SEE  ·  BLOCK  ·  CONTROL", inkWhite, false)
	plan := "Free plan"
	switch {
	case st.pro:
		plan = "Pro"
	case st.plan == "Disconnected":
		plan = "Sign in again"
	}
	c.text(end-2-len("v"+Version), y+1, "v"+Version, inkSoft, false)
	c.text(end-2-len(plan), y+2, plan, inkSoft, false)
	y += 5 + gap

	// The status.
	c.panel(x0, y, fw, 3, .8)
	dot, on, ink, by := "i-off", "Blocking is OFF", inkWhite, ""
	if st.blocking {
		dot, on, ink = "i-dot", "Blocking is ON", inkGreen
	}
	if st.app {
		by = " in the Privatize app"
	}
	x := c.draw(x0+(fw-3-len(on)-len(by))/2, y+1, dot, one(ink)) + 1
	x = c.text(c.text(x, y+1, on, ink, true), y+1, by, inkSoft, false)
	if lx := end - 3 - 14; st.blocking && x+2 < lx {
		for i := range 7 {
			t := .35 + .65*(1-float64(i)/6)*(.8+.2*math.Sin(turn*2.2-float64(i)))
			c.draw(lx+2*i, y+1, "light", one(mix(mix(night, inkDeep, .3), inkGreen, t*t)))
		}
	}
	y += 3

	// The menu.
	mw := artMenuWidth(fw, items)
	c.panel(x0, y, mw, mid, .8)
	step := 1
	if mid >= 2*n+3 {
		step = 2
	}
	iy := y + (mid-(step*(n-1)+1))/2
	for i, it := range items {
		mark, label := inkWhite, inkWhite
		if i == sel {
			mark, label = inkDark, inkDark
			for k := 1; k < mw-1; k++ {
				part := "m"
				if k == 1 {
					part = "l"
				} else if k == mw-2 {
					part = "r"
				}
				if step == 2 {
					rows := artTable["pill-"+part]
					c.put(x0+k, iy-1, []rune(rows[0])[0], inkGreen)
					c.put(x0+k, iy+1, []rune(rows[2])[0], inkGreen)
				}
				if step == 2 || part == "m" {
					c.fill(x0+k, iy, inkGreen)
				} else {
					c.draw(x0+k, iy, "bar-"+part, one(inkGreen))
				}
			}
		}
		c.draw(x0+3, iy, "i-"+it.key, one(mark))
		c.text(x0+7, iy, it.label, label, i == sel)
		iy += step
	}

	// The right side.
	bx, bw := x0+mw+1, fw-mw-1
	c.drawSide(bx, y, bw, mid, a.side(items[sel].key, st, f, bw-6), f, turn)
	y += mid

	// The keys, and what the chosen item does.
	c.panel(x0, y, fw, 3, 0)
	x = x0 + 2
	keys := [][2]string{{"k-move", "Move"}, {"k-enter", "Select"}, {"k-q", "Quit"}}
	if f.pane.open {
		keys[2] = [2]string{"k-esc", "Back"}
	}
	for _, k := range keys {
		x = c.text(c.draw(x, y+1, k[0], one(inkSoft))+1, y+1, k[1], inkWhite, false) + 3
	}
	about := items[sel].about
	if i := strings.LastIndexAny(about, ",;"); i > 0 && len(about) > end-3-x {
		about = about[:i]
	}
	if len(about) <= end-3-x && !f.pane.open {
		c.text(end-3-len(about), y+1, about, inkFaint, false)
	}
}

var tileMarks = map[string]string{"Lookups": "layers", "Lookups today": "layers", "On the list": "layers", "Since": "clock",
	"Today": "shield", "In all": "shield", "Companies": "who"}
