package cli

import (
	"math"
	"strconv"
	"strings"
)

// The menu with artwork, for a terminal that shows our font: the panel on privatize.net, as it is there.

const artH = 24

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

func (c *canvas) drawArt(st homeState, f screenFacts, items []homeItem, sel int, turn float64) {
	c.art = true
	w, h, n := c.w, c.h, len(items)
	fw := min(w-2, max(76, min(3*h-4, 100)))
	mid := min(h-11, max(19, 2*n+3))
	gap := min(2, (h-11-mid)/2)
	x0, y := (w-fw)/2, (h-11-mid-gap)/2
	end := x0 + fw

	// The swirl, a line, the name.
	c.draw(x0+2, y, "swirl", func(i, j int) rgb {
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
	mw := max(27, fw*32/100)
	for _, it := range items {
		mw = max(mw, 7+len([]rune(it.label))+3)
	}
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

	// The number in its box, and what's being blocked under it.
	bars := f.chart(fw - mw - 7)
	up := 7
	if bars != nil {
		if up = mid; mid >= 17 {
			up = max(11, mid-8)
		}
	} else if mid >= 17 {
		up = 8
	}
	bx, bw := x0+mw+1, fw-mw-1
	c.drawArtNumber(bx, y, bw, up, f, bars)
	if up < mid {
		c.drawArtLines(bx, y+up, bw, mid-up, st, f)
	}
	y += mid

	// The keys, and what the chosen item does.
	c.panel(x0, y, fw, 3, 0)
	x = x0 + 2
	for _, k := range [][2]string{{"k-move", "Move"}, {"k-enter", "Select"}, {"k-q", "Quit"}} {
		x = c.text(c.draw(x, y+1, k[0], one(inkSoft))+1, y+1, k[1], inkWhite, false) + 3
	}
	about := items[sel].about
	if i := strings.LastIndexAny(about, ",;"); i > 0 && len(about) > end-3-x {
		about = about[:i]
	}
	if len(about) <= end-3-x {
		c.text(end-3-len(about), y+1, about, inkFaint, false)
	}
}

// chart is one value for each bar, two to a cell of w.
func (f screenFacts) chart(w int) (v []int64) {
	w *= 2
	if f.fine != nil {
		return f.fine[max(0, len(f.fine)-w):]
	}
	if len(f.hours) == 0 {
		return nil
	}
	for i := range w {
		v = append(v, f.hours[i*len(f.hours)/w])
	}
	return v
}

var tileMarks = map[string]string{"Lookups": "shield", "Lookups today": "shield", "On the list": "layers", "Blocking for": "clock",
	"Watching for": "clock", "Companies": "layers", "Scams known": "warn", "List updated": "clock"}

func (c *canvas) drawArtNumber(x, y, w, h int, f screenFacts, bars []int64) {
	c.panel(x, y, w, h, .8)
	in, right := x+3, x+w-3
	c.text(in, y+1, strings.ToUpper(f.label), inkWhite, true)
	wide, icon := 24, 3
	if artWidth(f.big) > right-in-wide-3 {
		wide, icon = 20, 0
	}
	if artWidth(f.big) <= right-in-wide-3 {
		x := in
		for _, r := range f.big {
			x = c.draw(x, y+2, string(r), one(inkGreen))
		}
	} else {
		c.text(in, y+3, f.big, inkGreen, true)
	}
	tx := right - wide
	for i := range 3 { // under the title, which can need the whole width
		c.put(tx-2, y+2+i, '│', edge)
	}
	for i, t := range f.tiles[:min(3, len(f.tiles))] {
		if m := tileMarks[t[1]]; icon > 0 && m != "" {
			c.draw(tx, y+2+i, "i-"+m, one(inkSoft))
		}
		c.text(tx+icon, y+2+i, t[1], inkSoft, false)
		c.text(right-len([]rune(t[0])), y+2+i, t[0], inkWhite, true)
	}
	if bars == nil {
		if f.hint != "" {
			c.text(c.draw(in, y+h-2, "k-w", one(inkSoft))+1, y+h-2, clip(f.hint, right-in-4), inkSoft, false)
		}
		return
	}
	rows := max(1, min(5, h-8))
	most := int64(1)
	for _, n := range bars {
		most = max(most, n)
	}
	foot := y + h - 3
	high := func(n int64) int { // in eighths of a line; anything at all shows
		if n == 0 {
			return 0
		}
		return max(1, int(math.Round(float64(n)/float64(most)*float64(8*rows))))
	}
	for i := range len(bars) / 2 {
		l, r := high(bars[2*i]), high(bars[2*i+1])
		for k := range rows {
			key := "b"
			if k == 0 {
				key = "f"
			} else if max(l, r) <= 8*k {
				break
			}
			key += strconv.Itoa(max(0, min(8, l-8*k))) + strconv.Itoa(max(0, min(8, r-8*k)))
			c.draw(in+i, foot-k, key, one(mix(rgb{88, 160, 92}, rgb{190, 255, 180}, float64(k)/float64(max(1, rows-1)))))
		}
	}
	from := f.from
	if f.fine != nil {
		from = strconv.Itoa(len(bars)/2) + " seconds ago"
	}
	c.text(in, foot+1, from, inkSoft, false)
	c.text(in+len(bars)/2-3, foot+1, "now", inkSoft, false)
}

func (c *canvas) drawArtLines(x, y, w, h int, st homeState, f screenFacts) {
	c.panel(x, y, w, h, .8)
	in, right, n := x+3, x+w-3, h-4
	title := "ON THE LIST"
	if f.watching {
		title = "LIVE ACTIVITY"
	}
	ink := inkGreen
	if !st.blocking {
		ink = inkFaint
	}
	c.text(c.draw(in, y+1, "i-small", one(ink))+1, y+1, title, inkWhite, true)
	for i := range 3 {
		c.draw(right-3+i, y+1, "dash", one(mix(night, inkGreen, .55-.15*float64(i))))
	}
	for i := range right - in {
		c.put(in+i, y+2, '─', mix(night, edge, .6))
	}
	if !f.watching {
		for i, k := range onTheList[:min(n, len(onTheList))] {
			c.text(in, y+3+i, k[0], inkWhite, false)
			c.text(right-len(k[1]), y+3+i, k[1], inkSoft, false)
		}
		return
	}
	if len(f.live) == 0 {
		c.text(in, y+3, "Listening. Open an app or a website.", inkFaint, false)
	}
	for i, l := range f.live[:min(n, len(f.live))] {
		c.text(in, y+3+i, "[BLOCKED]", inkLime, true)
		c.text(in+11, y+3+i, clip(l.name, right-in-21), inkWhite, false)
		c.text(right-8, y+3+i, l.at.Format("15:04:05"), inkSoft, false)
	}
}
