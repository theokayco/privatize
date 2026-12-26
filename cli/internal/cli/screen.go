package cli

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/filter"
	"github.com/theokayco/privatize/cli/internal/logs"
	"github.com/theokayco/privatize/cli/internal/report"
)

// The menu as a full screen, drawn like the panel on privatize.net: the swirl beside the name, whether blocking is on, the
// menu, and beside it one number this computer really has with what's behind it. Everything is type, thin lines and dots:
// terminals draw letters built from blocks with gaps. It's on the terminal's second screen, as `privatize live` is, so
// leaving it puts back what was there. A window too small for it gets the card.

type rgb struct{ r, g, b float64 }

var (
	inkWhite = rgb{236, 233, 220} // the panel's bone
	inkSoft  = rgb{168, 184, 172}
	inkFaint = rgb{104, 124, 112}
	inkGreen = rgb{150, 244, 150}
	inkDeep  = rgb{58, 132, 78}
	inkDark  = rgb{8, 22, 14}
	edge     = rgb{84, 130, 90}
	edgeLit  = rgb{170, 224, 160}
	night    = rgb{7, 14, 11}
	dusk     = rgb{11, 23, 17}
)

func mix(a, b rgb, t float64) rgb {
	t = min(1, max(0, t))
	return rgb{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t}
}

type cell struct {
	r      rune
	fg, bg rgb
	lower  rgb // the lower half's background, for light finer than a row
	bold   bool
}

type canvas struct {
	w, h  int
	cells []cell
	full  bool // the terminal shows every colour; otherwise the nearest of 256, and no glow
	art   bool // drawn with our font: frames too
}

func newCanvas(w, h int, full bool) *canvas {
	c := &canvas{w: w, h: h, cells: make([]cell, w*h), full: full}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			b := night
			l := night
			if full {
				b, l = mix(night, dusk, float64(2*y)/float64(2*h)), mix(night, dusk, float64(2*y+1)/float64(2*h))
			}
			c.cells[y*w+x] = cell{r: ' ', bg: b, lower: l}
		}
	}
	return c
}

func (c *canvas) at(x, y int) *cell {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return &cell{}
	}
	return &c.cells[y*c.w+x]
}

func (c *canvas) put(x, y int, r rune, fg rgb) {
	p := c.at(x, y)
	p.r, p.fg, p.bold = r, fg, false
}

func (c *canvas) text(x, y int, s string, fg rgb, bold bool) int {
	for _, r := range s {
		c.put(x, y, r, fg)
		c.at(x, y).bold = bold
		x++
	}
	return x
}

// dots writes art made of dots, lighter at its top.
func (c *canvas) dots(x, y int, art []string, top, low rgb) {
	for j, row := range art {
		for i, r := range []rune(row) {
			if r != 0x2800 {
				c.put(x+i, y+j, r, mix(top, low, float64(j)/float64(len(art)-1)))
			}
		}
	}
}

// number writes n in digits four rows high, or in plain type where they don't fit. It returns the column after it.
func (c *canvas) number(x, y, w int, n string) int {
	wide := 0
	for _, r := range n {
		if digitDots[r] == nil {
			wide = w + 1
			break
		}
		wide += len([]rune(digitDots[r][0]))
	}
	if wide > w {
		return c.text(x, y+1, n, inkGreen, true)
	}
	for _, r := range n {
		c.dots(x, y, digitDots[r], inkGreen, mix(inkGreen, inkDeep, .35))
		x += len([]rune(digitDots[r][0]))
	}
	return x
}

func (c *canvas) fill(x, y int, bg rgb) { p := c.at(x, y); p.bg, p.lower = bg, bg }

// panel is a rounded frame, lit along the middle of its top and bottom.
func (c *canvas) panel(x, y, w, h int, lit float64) {
	col := func(i int) rgb {
		t := (float64(i)/float64(w-1) - .5) / .28
		if !c.full {
			return edge
		}
		return mix(edge, edgeLit, lit*math.Exp(-t*t))
	}
	for i := 1; i < w-1; i++ {
		c.put(x+i, y, '─', col(i))
		c.put(x+i, y+h-1, '─', col(i))
	}
	for j := 1; j < h-1; j++ {
		c.put(x, y+j, '│', edge)
		c.put(x+w-1, y+j, '│', edge)
	}
	c.put(x, y, '╭', edge)
	c.put(x+w-1, y, '╮', edge)
	c.put(x, y+h-1, '╰', edge)
	c.put(x+w-1, y+h-1, '╯', edge)
}

// pick is the chosen item: a bar of light.
func (c *canvas) pick(x, y, w int) {
	for i := range w {
		c.fill(x+i, y, inkGreen)
	}
}

// chip is text on a filled label.
func (c *canvas) chip(x, y int, s string, bg, fg rgb, bold bool) int {
	n := len([]rune(s)) + 2
	for i := range n {
		c.fill(x+i, y, bg)
	}
	c.text(x+1, y, s, fg, bold)
	return x + n
}

func (c *canvas) code(col rgb, back bool) string {
	k := 38
	if back {
		k = 48
	}
	r, g, b := int(col.r+.5), int(col.g+.5), int(col.b+.5)
	if c.full {
		return fmt.Sprintf("%d;2;%d;%d;%d", k, r, g, b)
	}
	return fmt.Sprintf("%d;5;%d", k, near256(r, g, b))
}

// plain256 are the colours of the 256 this screen uses: greys and greens that go together.
var plain256 = map[int][3]int{
	233: {18, 18, 18}, 235: {38, 38, 38}, 238: {68, 68, 68}, 242: {108, 108, 108}, 248: {168, 168, 168}, 255: {238, 238, 238},
	22: {0, 95, 0}, 65: {95, 135, 95}, 71: {95, 175, 95}, 120: {135, 255, 135}, 151: {175, 215, 175},
}

func near256(r, g, b int) int {
	best, id := 1<<30, 0
	for i, c := range plain256 {
		if d := (c[0]-r)*(c[0]-r) + (c[1]-g)*(c[1]-g) + (c[2]-b)*(c[2]-b); d < best || d == best && i < id {
			best, id = d, i
		}
	}
	return id
}

// lines is the canvas as text with colour codes, one string a row.
func (c *canvas) lines() []string {
	out := make([]string, c.h)
	for y := range out {
		var b strings.Builder
		last := ""
		for x := range c.w {
			p := *c.at(x, y)
			drawn := false
			if c.art {
				if key := frameArt[p.r]; key != "" {
					p.r = []rune(artTable[key][0])[0]
				}
				drawn = p.r >= 0x10A000
			}
			if p.r == ' ' && p.bg != p.lower && c.full && !c.art { // Apple's Terminal leaves hairlines around ▀
				p.r, p.fg, p.bg = '▀', p.bg, p.lower
			} else {
				p.bg = mix(p.bg, p.lower, .5)
			}
			style := "\x1b[0;" + c.code(p.bg, true)
			if p.r != ' ' {
				if p.bold {
					style += ";1"
				}
				style += ";" + c.code(p.fg, false)
			}
			if style += "m"; style != last {
				b.WriteString(style)
				last = style
			}
			b.WriteRune(p.r)
			if drawn && x+1 < c.w && c.at(x+1, y).r < 0x10A000 { // say where the next letter goes, however wide a terminal takes these for
				fmt.Fprintf(&b, "\x1b[%dG", x+2)
			}
		}
		b.WriteString("\x1b[0m")
		out[y] = b.String()
	}
	return out
}

// Drawn in braille dots: the swirl from the logo's own artwork in two sizes, the name, and the digits.
var (
	swirlTall = []string{
		"⠀⠀⠀⠀⢀⣀⣀⡀⠈⠉⠲⢦⡀⠀⠀⠀",
		"⠀⢀⣴⠿⠛⠛⠛⠻⢷⣄⠀⠀⢻⣦⠀⠀",
		"⢰⠏⠀⠀⢀⣀⡀⠀⠀⢹⡆⠀⠀⣿⡆⠀",
		"⠇⠀⣠⡾⠋⠉⠉⠀⠀⠘⠁⠀⢀⣿⠇⠀",
		"⠀⢰⣿⠁⠀⢀⡄⠀⠀⣀⣀⣠⡾⠋⠀⢰",
		"⠀⠸⣿⠀⠀⠸⣇⠀⠀⠈⠉⠁⠀⠀⣰⠇",
		"⠀⠀⠻⣧⠀⠀⠙⢷⣦⣤⣤⣤⣶⠟⠁⠀",
		"⠀⠀⠀⠈⠳⠦⣀⡀⠈⠉⠉⠁⠀⠀⠀⠀",
	}
	swirlSmall = []string{
		"⠀⠀⠀⢀⣀⣀⣀⠈⠙⠲⣄⡀⠀⠀",
		"⠀⣰⠞⠋⠉⠉⠙⠻⣆⠀⠈⢷⡀⠀",
		"⡼⠁⢀⣠⡤⠤⠀⠀⢹⠀⠀⢸⡇⠀",
		"⠁⢠⡿⠁⠀⠀⠀⠀⠀⠀⢀⣾⠃⢀",
		"⠀⢸⡇⠀⠀⣇⠀⠀⠒⠚⠋⠁⢀⡞",
		"⠀⠈⢷⡀⠀⠹⣦⣄⣀⣀⣠⡴⠏⠀",
		"⠀⠀⠈⠙⠦⣄⡀⠉⠉⠉⠁⠀⠀⠀",
	}
	nameDots = []string{
		"⠀⣸⡟⠛⠛⢻⡆⢰⡟⠛⠛⢻⡆⠀⣼⠇⠀⢸⣇⠀⢀⣴⠟⠀⣠⣾⡇⠀⠘⠛⣿⠛⠛⠀⢠⡟⠀⠘⠛⠛⣻⡿⠃⢠⡿⠛⠛⠛⠛⠀",
		"⢀⣿⠶⠶⠶⠟⠁⣾⠷⢶⡶⠞⠁⢠⡟⠀⠀⠈⣿⣠⡾⠁⢀⣴⣟⣸⡇⠀⠀⢰⡏⠀⠀⠀⣾⠃⠀⠀⣠⡾⠋⠀⠀⣼⠷⠶⠶⠀⠀⠀",
		"⣸⠇⠀⠀⠀⠀⢸⡏⠀⠈⣿⠀⠀⣾⠃⠀⠀⠀⣿⠋⠀⣠⡟⠉⠉⢹⡇⠀⠀⣾⠁⠀⠀⢰⡏⠀⣤⣾⣯⣤⣤⡄⢰⣿⣤⣤⣤⡄⠀⠀",
	}
	digitDots = map[rune][]string{
		'0': {"⣴⡿⠿⢿⣦⠀", "⣿⡇⠀⢸⣿⠀", "⣿⡇⠀⢸⣿⠀", "⠻⣷⣶⣾⠟⠀"},
		'1': {"⢀⣴⣾⡇⠀⠀", "⠈⠉⣿⡇⠀⠀", "⠀⠀⣿⡇⠀⠀", "⠀⠀⣿⡇⠀⠀"},
		'2': {"⣴⡿⠿⢿⣦⠀", "⠉⠁⢀⣼⡿⠀", "⢀⣴⡿⠋⠀⠀", "⣾⣿⣷⣶⣶⠀"},
		'3': {"⣴⡿⠿⢿⣦⠀", "⠀⣤⣤⣼⡿⠀", "⠀⠉⠉⢹⣿⠀", "⠻⣷⣶⣾⠟⠀"},
		'4': {"⠀⠀⣼⣿⡇⠀", "⢀⣾⡿⣿⡇⠀", "⣾⣿⣥⣿⣧⠀", "⠉⠉⠉⣿⡏⠀"},
		'5': {"⣿⡿⠿⠿⠿⠀", "⣿⣧⣤⣤⡀⠀", "⠉⠉⠉⢹⣿⠀", "⠻⣷⣶⣾⠟⠀"},
		'6': {"⣴⡿⠿⢿⣦⠀", "⣿⣧⣤⣤⡀⠀", "⣿⡏⠉⢹⣿⠀", "⠻⣷⣶⣾⠟⠀"},
		'7': {"⠿⠿⠿⢿⣿⠀", "⠀⠀⢀⣿⠇⠀", "⠀⠀⣾⡏⠀⠀", "⠀⣸⡿⠀⠀⠀"},
		'8': {"⣴⡿⠿⢿⣦⠀", "⢿⣧⣤⣼⡿⠀", "⣿⡏⠉⢹⣿⠀", "⠻⣷⣶⣾⠟⠀"},
		'9': {"⣴⡿⠿⢿⣦⠀", "⢿⣧⣤⣼⣿⠀", "⠀⠉⠉⢹⣿⠀", "⠻⣷⣶⣾⠟⠀"},
		',': {"⠀⠀⠀", "⠀⠀⠀", "⢀⣀⠀", "⣸⠟⠀"},
	}
)

func (c *canvas) swirl(x, y int, art []string, turn float64) {
	h, w := float64(len(art)), float64(len([]rune(art[0])))
	for j, row := range art {
		for i, r := range []rune(row) {
			if r == 0x2800 {
				continue
			}
			a := math.Atan2((float64(j)+.5-h/2)*2, float64(i)+.5-w/2)
			t := .5 + .5*math.Cos(a-turn)
			c.put(x+i, y+j, r, mix(rgb{66, 158, 88}, rgb{186, 255, 178}, t*t))
		}
	}
}

// screenFacts is what the screen shows: only what this computer knows. With the filter on that's today's counts;
// otherwise it's what the list on this computer holds.
type screenFacts struct {
	big, label string
	tiles      [][2]string
	hours      []int64    // blocked in each hour of today so far, or in each of the last seconds
	from       string     // what the first of them is
	fine       []int64    // the last seconds, by the half
	live       []liveLine // blocked while the menu is open, newest first
	watching   bool
	feed       *liveView // what the Privatize app blocks, watched from the menu
	hint       string    // what w does, when it does something
}

type liveLine struct {
	at   time.Time
	name string
}

// saw adds a lookup the filter blocked to the live lines, once when it's asked for several times in a row.
func (f *screenFacts) saw(e filter.Event) {
	if e.Kind != "q" || !e.Blocked || strings.HasSuffix(e.Name, filter.CheckSuffix) || len(f.live) > 0 && f.live[0].name == e.Name {
		return
	}
	f.live = append([]liveLine{{time.UnixMilli(e.Time), e.Name}}, f.live[:min(len(f.live), 7)]...)
}

func (a *App) facts(st homeState) screenFacts {
	if st.stats != nil {
		s := st.stats
		f := screenFacts{big: report.Number(int(s.Blocked)), label: "Tracking requests blocked today", tiles: [][2]string{
			{report.Number(int(s.Lookups)), "Lookups today"}, {report.Number(s.Rules), "On the list"}}}
		if st.since > 0 {
			f.tiles = append(f.tiles, [2]string{forText(a.Now().Sub(time.Unix(st.since, 0))), "Blocking for"})
		}
		if len(s.Hours) == 24 && s.Blocked > 0 {
			f.hours, f.from = s.Hours[:a.Now().Hour()+1], "midnight"
		}
		return f
	}
	m := data.Current()
	f := screenFacts{big: report.Number(m.ListSizes["data-collectors"]), label: "Data collector addresses it knows", tiles: [][2]string{
		{report.Number(m.Companies), "Companies"}, {report.Number(m.ListSizes["scam"]), "Scams known"}}}
	if t, err := time.Parse("2006-01-02", m.ListVersion); err == nil {
		f.tiles = append(f.tiles, [2]string{t.Format("2 Jan"), "List updated"})
	}
	return f
}

// forText is a length of time in its two largest units: 2h 14m, 3d 4h.
func forText(d time.Duration) string {
	m := max(0, int(d.Minutes()))
	switch {
	case m < 60:
		return fmt.Sprintf("%dm", m)
	case m < 24*60:
		return fmt.Sprintf("%dh %dm", m/60, m%60)
	}
	return fmt.Sprintf("%dd %dh", m/1440, m%1440/60)
}

var itemMarks = map[string]string{"live": "▶", "app": "⊞", "block": "◉", "allow": "○", "check": "∞", "who": "⌕", "plan": "◆", "help": "›_", "quit": "×", "link": "⊞", "email": "@", "back": "‹", "skip": "›"}

const (
	wideW            = 78 // from here the number has its box beside the menu, and the swirl its place
	screenW, screenH = 64, 21
)

func (a *App) termSize() (int, int) {
	if a.Width > 0 {
		return a.Width, a.Height
	}
	return terminalSize()
}

func (a *App) screenFits() bool {
	w, h := a.termSize()
	switch os.Getenv("TERM") {
	case "linux", "vt100", "vt220", "ansi": // a plain console: few colours and no such characters
		return false
	}
	return a.Color && a.OutIsTTY && w >= screenW && h >= screenH
}

// drawScreen draws one moment. rise goes from 0 to 1 as the screen comes up; turn moves the light around the swirl.
// watched puts what's seen from the menu in place of the standing facts, while it watches.
func (f screenFacts) watched(now time.Time) screenFacts {
	v := f.feed
	if v == nil {
		return f
	}
	v.roll(now)
	f.big, f.label, f.watching, f.live = report.Number(v.stopped), "Tracking requests blocked", true, nil
	f.tiles = [][2]string{{report.Number(v.lookups), "Lookups"}, {report.Number(len(v.companies)), "Companies"}, {forSeconds(now.Sub(v.began)), "Watching for"}}
	for _, e := range v.recent {
		if e.status == stBlocked && len(f.live) < 12 {
			f.live = append(f.live, liveLine{e.at, e.host})
		}
	}
	const seconds = liveBuckets / 2
	f.hours, f.from = make([]int64, seconds), strconv.Itoa(seconds)+" seconds ago"
	for i := range int64(seconds) {
		k := v.bucketAt - 2*i
		f.hours[seconds-1-i] = int64(v.bucket[k%liveBuckets] + v.bucket[(k-1)%liveBuckets])
	}
	f.fine = make([]int64, liveBuckets)
	for i := range int64(liveBuckets) {
		f.fine[liveBuckets-1-i] = int64(v.bucket[(v.bucketAt-i)%liveBuckets])
	}
	return f
}

func forSeconds(d time.Duration) string {
	if s := max(0, int(d.Seconds())); s < 60 {
		return strconv.Itoa(s) + "s"
	}
	return forText(d)
}

func (a *App) drawScreen(w, h int, st homeState, f screenFacts, items []homeItem, sel int, rise, turn float64) *canvas {
	c := newCanvas(w, h, fullColour())
	f = f.watched(a.Now())
	if a.art && w >= wideW && h >= artH {
		c.drawArt(st, f, items, sel, turn)
		c.rise(rise)
		return c
	}
	two, n := w >= wideW, len(items)

	// Room first. The parts, top to bottom: the name, the status, the menu, the keys.
	head, gap, step, foot := 5, 0, 1, 1
	least := n + 2
	if two {
		head, least = 7, max(least, 10)
	}
	tall := least
	need := func() int { return head + gap + 3 + tall + foot }
	if two && need() > h {
		head = 5
	}
	if tall, step = 2*n+3, 2; need() > h {
		tall, step = least, 1
	}
	if foot = 3; need() > h {
		foot = 1
	}
	if head++; !two || head != 8 || need() > h {
		head--
	}
	if step == 1 && two {
		tall += min(h-need(), 2*n+3-tall)
	}
	if gap = 1; need() > h {
		gap = 0
	}
	if step == 2 && two && len(f.hours) > 1 && need() < h {
		tall++
	}
	fw := min(w-4, 128)
	x0, y := (w-fw)/2, (h-need())/2
	end := x0 + fw

	// The swirl, a line, the name.
	nx, ny := x0+2, y+1
	if head == 5 {
		ny = y
	} else {
		art := swirlTall
		if head == 7 {
			art = swirlSmall
		}
		c.swirl(x0+1, y, art, turn)
		nx = x0 + 1 + 2*len(art) + 5
		for i := 1; i < head-1; i++ {
			c.put(nx-3, y+i, '│', edgeLit)
		}
	}
	plan := "Free plan"
	switch {
	case st.pro:
		plan = "Pro"
	case st.plan == "Disconnected":
		plan = "Sign in again"
	}
	c.dots(nx, ny, nameDots, inkWhite, inkWhite)
	under := ny + 4
	if head == 5 {
		under = ny + 3
	}
	x := 0
	if two {
		x = c.text(nx, under, "SEE  ·  BLOCK  ·  CONTROL", inkSoft, false)
	} else { // with no box for the number, it's here
		x = c.text(c.text(nx, under, f.big+" ", inkGreen, true), under, strings.ToLower(f.label), inkSoft, false)
	}
	v := "v" + Version
	if nx+len([]rune(nameDots[0]))+len(plan)+4 < end {
		c.text(end-2-len(v), ny, v, inkSoft, false)
		c.text(end-2-len(plan), ny+1, plan, inkSoft, false)
	} else {
		if plan += " · " + v; x+2+len(plan) > end-2 {
			plan = v
		}
		c.text(end-2-len([]rune(plan)), under, plan, inkSoft, false)
	}
	y += head + gap

	// The status.
	c.panel(x0, y, fw, 3, .8)
	dot, on, onInk, by := "○", "Blocking is off", inkWhite, ""
	if st.blocking {
		dot, on, onInk = "●", "Blocking is on", inkGreen
	}
	if st.app {
		by = " in the Privatize app"
	}
	x = c.text(x0+(fw-len(on)-len(by)-3)/2, y+1, dot+"  "+on, onInk, true)
	x = c.text(x, y+1, by, inkSoft, false)
	if st.blocking && x+2 < end-4-12 {
		c.lights(end-4-12, y+1, 12, turn)
	}
	y += 3

	// The menu.
	mw := fw
	if two {
		mw = max(31, min(36, fw*3/10))
		for _, it := range items {
			mw = max(mw, 8+len([]rune(it.label))+7)
		}
	}
	c.panel(x0, y, mw, tall, .8)
	iy := y + 2
	if step == 1 {
		iy = y + 1 + (tall-2-n)/2
	}
	for i, it := range items {
		mark, label, about := inkSoft, inkWhite, inkFaint
		if i == sel {
			c.pick(x0+2, iy, mw-4)
			mark, label, about = inkDark, inkDark, inkDark
		}
		c.text(x0+4, iy, itemMarks[it.key], mark, false)
		c.text(x0+8, iy, it.label, label, i == sel)
		if !two {
			c.text(x0+28, iy, clip(it.about, fw-35), about, false)
		}
		c.text(x0+mw-5, iy, strconv.Itoa(i+1), about, false)
		iy += step
	}
	if two {
		bx, bw, low := x0+mw+1, fw-mw-1, 0
		if tall >= 16 {
			low = tall - 8
			if len(f.hours) > 1 {
				low = max(6, min(7, tall-12))
			}
		}
		c.drawNumber(bx, y, bw, tall-low, f)
		if low > 0 {
			c.drawLines(bx, y+tall-low, bw, low, st, f, turn)
		}
	}
	y += tall

	// The keys, and what the chosen item does.
	if foot == 3 {
		c.panel(x0, y, fw, 3, 0)
		y++
	}
	x = c.keys(x0+3, y)
	if f.hint != "" && f.feed == nil && two {
		x = c.text(c.text(x+3, y, "w", inkGreen, true)+2, y, "Live numbers", inkSoft, false)
	}
	if two {
		about := items[sel].about
		if i := strings.LastIndexAny(about, ",;"); i > 0 && len(about) > end-3-x {
			about = about[:i]
		}
		if len(about) <= end-3-x {
			c.text(end-3-len(about), y, about, inkFaint, false)
		}
	}

	c.rise(rise)
	return c
}

// rise is the screen coming up out of the dark, from its top.
func (c *canvas) rise(rise float64) {
	if rise >= 1 {
		return
	}
	for i := range c.cells {
		p := &c.cells[i]
		t := min(1, max(0, rise*2-float64(i/c.w)/float64(c.h)))
		p.fg, p.bg, p.lower = mix(night, p.fg, t), mix(night, p.bg, t), mix(night, p.lower, t)
	}
}

// lights are slanted strokes that run from bright to dark.
func (c *canvas) lights(x, y, n int, turn float64) {
	for i := range n {
		t := .5 + .5*math.Sin(turn*2.2-float64(i)*.55)
		c.put(x+i, y, '╱', mix(mix(night, inkDeep, .5), inkGreen, t*t))
	}
}

// drawNumber is the box with the number, the figures behind it, and what was blocked hour by hour.
func (c *canvas) drawNumber(x, y, w, h int, f screenFacts) {
	c.panel(x, y, w, h, .8)
	in, right := x+3, x+w-3
	beside, chart := w >= 62, len(f.hours) > 1 && h >= 11
	if chart && h >= 13 || !chart && h == 8 {
		y++
		h--
	}
	c.text(in, y+1, strings.ToUpper(f.label), inkWhite, true)
	ty, tx, room := y+6, in, right-in
	if beside {
		ty, tx, room = y+2, right-21, right-in-24
		for i := range 4 {
			c.put(tx-2, y+2+i, '│', edge)
		}
	}
	c.number(in, y+2, room, f.big)
	for i, t := range f.tiles[:max(0, min(3, len(f.tiles), h-(ty-y)-1))] {
		c.text(tx, ty+i, t[1], inkSoft, false)
		c.text(right-len([]rune(t[0])), ty+i, t[0], inkWhite, true)
	}
	if !chart || !beside {
		return
	}
	rows := min(6, h-9)
	top := y + h - 2 - rows
	last := c.bars(in, top, right-in, rows, f.hours)
	end := c.text(in, top+rows, f.from, inkFaint, false)
	if last-3 > end+1 {
		c.text(last-3, top+rows, "now", inkFaint, false)
	}
}

// drawLines is what the filter blocks while the menu is open. Without the filter it's a few of the addresses on the list.
func (c *canvas) drawLines(x, y, w, h int, st homeState, f screenFacts, turn float64) {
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
	c.text(c.text(in, y+1, "●  ", ink, false), y+1, title, inkWhite, true)
	if st.blocking {
		c.lights(right-6, y+1, 6, turn)
	}
	for i := range right - in {
		c.put(in+i, y+2, '─', mix(night, edge, .5))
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
		c.text(in, y+3+i, "[BLOCKED]", inkGreen, true)
		c.text(in+11, y+3+i, clip(l.name, right-in-21), inkWhite, false)
		c.text(right-8, y+3+i, l.at.Format("15:04:05"), inkSoft, false)
	}
}

// onTheList are data collectors nearly everyone meets, each on the list (TestOnTheList).
var onTheList = [][2]string{
	{"connect.facebook.net", "Meta"}, {"doubleclick.net", "Google Ads"}, {"ads.tiktok.com", "TikTok"},
	{"amazon-adsystem.com", "Amazon Ads"}, {"google-analytics.com", "Google Analytics"}, {"appsflyer.com", "AppsFlyer"},
	{"criteo.com", "Criteo"}, {"app-measurement.com", "Google Analytics"},
}

// bars is one bar an hour, made of dots so it has four steps in every row. It returns the column after the last bar.
func (c *canvas) bars(x, y, w, rows int, v []int64) (end int) {
	most := int64(1)
	for _, n := range v {
		most = max(most, n)
	}
	each := min(6, max(1, (w+1)/len(v)))
	for i, n := range v {
		high := int(math.Round(float64(n) / float64(most) * float64(4*rows)))
		if n > 0 {
			high = max(high, 1)
		}
		for k := range rows {
			if d := min(4, high-4*k); d > 0 {
				for j := range max(1, each-1) {
					c.put(x+i*each+j, y+rows-1-k, []rune("⣀⣤⣶⣿")[d-1], mix(inkDeep, inkGreen, float64(4*k+d)/float64(4*rows)))
				}
			}
		}
	}
	return x + len(v)*each - min(1, each-1)
}

func (c *canvas) keys(x, y int) int {
	for _, k := range [][2]string{{"↑ ↓", "Move"}, {"↵", "Choose"}, {"q", "Quit"}} {
		x = c.chip(x, y, k[0], rgb{34, 62, 48}, inkWhite, false)
		x = c.text(x+1, y, k[1], inkSoft, false) + 3
	}
	return x
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:max(0, n-1)]) + "…"
}

func feedEvents(s *liveSource) <-chan logs.Event {
	if s == nil {
		return nil
	}
	return s.events
}

func feedFailed(s *liveSource) <-chan error {
	if s == nil {
		return nil
	}
	return s.failed
}

// menuFeed watches lookups as `privatize live` does, for the numbers on the menu.
func (a *App) menuFeed() (*liveSource, *liveView) {
	ix, _, err := data.Index()
	if err != nil {
		return nil, nil
	}
	// Ctrl-C at the password stops only this, and w asks again.
	ctx, done := signal.NotifyContext(context.Background(), os.Interrupt)
	src, err := a.captureSource(ctx)
	if err != nil {
		done()
		return nil, nil
	}
	stop := src.stop
	src.stop = func() { done(); stop() }
	v := newLiveView(ix, src.label, src.idle, a.Color, time.Now())
	v.here = true
	on, names := a.blockingNow()
	v.setBlocking(on, names, a.blockedSet())
	a.noteApp(v)
	return src, v
}

// fullColour says whether the terminal takes any colour, not only the nearest of 256.
func fullColour() bool {
	v := os.Getenv("COLORTERM")
	return v == "truecolor" || v == "24bit"
}

// screenMenu is the menu on the full screen. ok is false when this terminal can't show it.
func (a *App) screenMenu(st homeState, items []homeItem) (choice string, ok bool) {
	if !a.screenFits() {
		return "", false
	}
	raw := a.Raw
	if raw == nil {
		raw = rawScreen
	}
	a.art = a.Raw == nil && a.artReady()
	restore, err := raw()
	if err != nil {
		return "", false
	}
	const enter, leave = "\x1b[?1049h\x1b[?25l\x1b[2J", "\x1b[0m\x1b[?25h\x1b[?1049l"
	fmt.Fprint(a.Out, enter)
	defer func() {
		fmt.Fprint(a.Out, leave)
		restore()
	}()
	f := a.facts(st)
	var feed *liveSource
	if st.app && a.Raw == nil && liveSupported {
		f.hint = "Show live numbers (needs your password)"
	}
	defer func() {
		if feed != nil {
			feed.stop()
		}
	}()
	var events chan filter.Event
	if st.stats != nil && a.Raw == nil {
		if fc, err := filter.Dial(); err == nil { // for people who can use sudo; the names are only shown, never kept
			events, f.watching = fc.Events, true
			defer fc.Close()
		}
	}
	// Over ssh only the opening moves: the rest would send pictures down the line all the time.
	motion, still := a.logoMotion() && a.Raw == nil, os.Getenv("SSH_CONNECTION") != ""
	began, checked, pressed, turned := time.Now(), time.Now(), time.Now(), 0.0
	sel, instant := 0, 0
	var shown []string
	sw, sh := 0, 0
	for {
		w, h := a.termSize()
		if w != sw || h != sh {
			fmt.Fprint(a.Out, "\x1b[0m\x1b[2J")
			shown, sw, sh = nil, w, h
		}
		for more := true; more; {
			select {
			case e, open := <-events:
				if !open {
					events, f.watching = nil, false
				} else {
					f.saw(e)
				}
			case e := <-feedEvents(feed):
				f.feed.add(e, time.Now())
			case <-feedFailed(feed):
				feed.stop()
				feed, f.feed = nil, nil
			default:
				more = false
			}
		}
		rise, turn := 1.0, -2.2
		if motion {
			rise = min(1, time.Since(began).Seconds()/.45)
			// Five steps a second, and at rest a minute after the last key.
			if !still && time.Since(pressed) < time.Minute {
				turned = math.Floor(time.Since(began).Seconds()*5) / 5
			}
			turn += turned * .7
		}
		lines := a.drawScreen(w, h, st, f, items, sel, rise, turn).lines()
		var out strings.Builder
		for y, l := range lines {
			if shown == nil || shown[y] != l {
				fmt.Fprintf(&out, "\x1b[%d;1H%s", y+1, l)
			}
		}
		if out.Len() > 0 {
			fmt.Fprint(a.Out, "\x1b[?2026h"+out.String()+"\x1b[?2026l")
		}
		shown = lines
		if rise < 1 {
			time.Sleep(16 * time.Millisecond)
			continue
		}
		var keys []string
		if a.Raw != nil || a.keys != nil && a.keys.Buffered() > 0 {
			keys = []string{a.readKey()}
		} else { // a read gives up after a tenth of a second, so the light moves and a new window size is seen
			buf := make([]byte, 64)
			asked := time.Now()
			n, _ := a.In.Read(buf)
			keys = keyNames(string(buf[:n]))
			if n == 0 && time.Since(asked) < 50*time.Millisecond {
				if instant++; instant > 50 { // the terminal went away
					return "quit", true
				}
				time.Sleep(100 * time.Millisecond)
			} else {
				instant = 0
			}
		}
		if len(keys) > 0 {
			pressed = time.Now()
		}
		for _, k := range keys {
			switch k {
			case "up", "k":
				sel = (sel - 1 + len(items)) % len(items)
			case "down", "j", "tab", "\t":
				sel = (sel + 1) % len(items)
			case "enter", "\r", "\n":
				return items[sel].key, true
			case "w":
				if f.hint == "" || feed != nil {
					continue
				}
				// Out of the screen for the password, which is sudo's to ask, and back.
				fmt.Fprint(a.Out, leave)
				restore()
				if src, v := a.menuFeed(); src != nil {
					feed, f.feed = src, v
				}
				if restore, err = raw(); err != nil {
					restore = func() {}
					return "quit", true
				}
				fmt.Fprint(a.Out, enter)
				shown = nil
			case "q", "esc", "ctrl-c", "ctrl-d", "eof", "\x03", "\x04":
				return "quit", true
			default:
				if d, err := strconv.Atoi(k); err == nil && d >= 1 && d <= len(items) {
					return items[d-1].key, true
				}
			}
		}
		if st.stats != nil && time.Since(checked) > 3*time.Second { // the filter writes its counts every 15 seconds
			checked = time.Now()
			if s, got := filter.LoadStatus(); got {
				st.stats = &s
				g := a.facts(st)
				g.live, g.watching, g.feed, g.hint = f.live, f.watching, f.feed, f.hint
				f = g
			}
		}
	}
}
