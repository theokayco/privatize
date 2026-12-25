package cli

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// The Privatize swirl in braille dots, three rows, drawn from web/assets/swirl-lock.png (the
// swirl without the lock, its four arms).
var logoSwirl = [3]string{"⣠⠶⠶⣯⢳⡄", "⢣⡟⡁⢈⡼⢧", "⠘⢧⣻⠶⠶⠋"}

// The green of the screens on privatize.net, a little stronger so it reads on a white terminal too, and a darker one for
// lines (xterm 256 colours).
const (
	logoGreen = 114
	lineGreen = 65
)

// The swirl comes up out of the dark into that green.
var logoFade = []int{22, 22, 28, 65, 65, 71, logoGreen}

// The wordmark: heavy slanted letters with a cut through the middle, as painted on the panel on privatize.net. Drawn by
// hand in four rows. Every upright is two columns wide and every row leans half a column further than the one below it:
// rows 0 and 2 sit on whole columns, rows 1 and 3 half a column over. Two stand-ins keep the letters lined up here:
// ^ is a block without its lowest quarter, and _ one without its highest quarter, which makes the cut.
var logoLetters = map[rune][4]string{
	'P': {"██^^^█▙", "▐█▙▄▄▟█▘", "__     ", "▐█▌     "},
	'R': {"██^^^█▙", "▐█▙▄▄▟█▘", "__ __  ", "▐█▌ ▐█▌ "},
	'I': {"██", "▐█▌", "__", "▐█▌"},
	'V': {"██   ██", " ██  ██ ", " __ __ ", "  ▐██▌  "},
	'A': {"  ███  ", " ▐█▌▐█▌ ", "_______", "▐█▌  ▐█▌"},
	'T': {"^^██^^", "  ▐█▌  ", "  __  ", "  ▐█▌  "},
	'Z': {"^^^^███", "   ▟█▛  ", " ___   ", "▐██▆▆▆▆ "},
	'E': {"██^^^^", "▐█▙▄▄▖ ", "__    ", "▐██▆▆▆ "},
}

// logoLean is how many columns in each row starts, so the letters slant.
var logoLean = [4]int{2, 1, 1, 0}

// logoKern is where two slanted sides leave a hole: the letters move together by a column.
var logoKern = map[string]int{"VA": 1, "AT": 1}

// logoRows lays the wordmark out: four rows of runes, equally long.
func logoRows(word string) [4][]rune {
	var rows [4][]rune
	x, last := 0, ""
	for _, c := range word {
		x -= logoKern[last+string(c)]
		for r, line := range logoLetters[c] {
			for i, g := range []rune(line) {
				if g != ' ' {
					for len(rows[r]) <= logoLean[r]+x+i {
						rows[r] = append(rows[r], ' ')
					}
					rows[r][logoLean[r]+x+i] = g
				}
			}
		}
		x += len([]rune(logoLetters[c][0])) + 1
		last = string(c)
	}
	width := 0
	for _, r := range rows {
		width = max(width, len(r))
	}
	for r := range rows {
		for len(rows[r]) < width {
			rows[r] = append(rows[r], ' ')
		}
	}
	return rows
}

// noLight is a glint off the logo: no light on it.
const noLight = -1000

// logoMotion says whether the logo moves: in a colour terminal, unless PRIVATIZE_NO_MOTION is set.
func (a *App) logoMotion() bool {
	return a.Color && a.OutIsTTY && os.Getenv("PRIVATIZE_NO_MOTION") == "" && os.Getenv("CI") == ""
}

// logoWidth is the wordmark's width, and with the swirl beside it.
func logoWidth() (word, both int) {
	word = len(logoRows("PRIVATIZE")[0])
	return word, word + len([]rune(logoSwirl[0])) + 3
}

func (a *App) termWidth() int {
	if a.Width > 0 {
		return a.Width
	}
	w, _ := terminalSize()
	return w
}

// lit is one cell of the word, with the light at column glint.
func lit(c rune, x, glint int) string {
	g := string(c)
	switch c {
	case ' ':
		return " "
	case '^': // terminals have no such block, so it's the lowest quarter, inverted
		g = "\x1b[7m▂\x1b[27m"
	case '_':
		g = "▆"
	}
	switch d := glint - x; {
	case d >= 0 && d < 3:
		return "\x1b[38;5;194m" + g + "\x1b[0m" // the light itself
	case d >= 3 && d < 6:
		return "\x1b[38;5;157m" + g + "\x1b[0m" // just behind it
	}
	return fmt.Sprintf("\x1b[38;5;%dm%s\x1b[0m", logoGreen, g)
}

// swirlRows is the swirl moved down half a character, so its three rows sit in the middle of the word's four.
func swirlRows() [4]string {
	upper := func(c rune) rune { return c&0x01<<2 | c&0x02<<5 | c&0x08<<2 | c&0x10<<3 } // its top half, at the bottom
	lower := func(c rune) rune { return c&0x04>>2 | c&0x40>>5 | c&0x20>>2 | c&0x80>>3 } // its bottom half, at the top
	var out [4]string
	for r := range out {
		row := make([]rune, len([]rune(logoSwirl[0])))
		for x := range row {
			if r < 3 {
				row[x] |= upper([]rune(logoSwirl[r])[x])
			}
			if r > 0 {
				row[x] |= lower([]rune(logoSwirl[r-1])[x])
			}
			if row[x] == 0 {
				row[x] = ' '
			} else {
				row[x] += 0x2800
			}
		}
		out[r] = string(row)
	}
	return out
}

// logoLines is the logo at one moment: the swirl (if it's there) in colour col, the word's columns before upTo, the
// light at glint.
func logoLines(swirl bool, col, upTo, glint int) []string {
	out := make([]string, 4)
	sw := swirlRows()
	for r, row := range logoRows("PRIVATIZE") {
		var w strings.Builder
		if swirl {
			w.WriteString(fmt.Sprintf("\x1b[38;5;%dm%s\x1b[0m   ", col, sw[r]))
		}
		for x := 0; x < len(row) && x < upTo; x++ {
			w.WriteString(lit(row[x], x, glint))
		}
		out[r] = w.String()
	}
	return out
}

// animateLogo draws the logo, each line through wrap, and plays it: the swirl comes up, then a light runs along and
// leaves the word behind. Still with PRIVATIZE_NO_MOTION.
func (a *App) animateLogo(swirl bool, wrap func(string) string) {
	width, _ := logoWidth()
	draw := func(col, upTo, glint int, again bool) {
		if again {
			fmt.Fprint(a.Out, "\x1b[4A")
		}
		for _, l := range logoLines(swirl, col, upTo, glint) {
			fmt.Fprint(a.Out, "\r\x1b[K"+wrap(l)+"\n")
		}
	}
	if !a.logoMotion() {
		draw(logoGreen, width, noLight, false)
		return
	}
	fmt.Fprint(a.Out, "\x1b[?25l")
	defer fmt.Fprint(a.Out, "\x1b[?25h")
	frame := 24 * time.Millisecond
	draw(logoFade[0], 0, noLight, false)
	for _, c := range logoFade[1:] { // the swirl comes up, the word not there yet
		time.Sleep(2 * frame)
		draw(c, 0, noLight, true)
	}
	for x := 0; x <= width+6; x += 2 {
		draw(logoGreen, min(x+1, width), x, true)
		time.Sleep(frame)
	}
	draw(logoGreen, width, noLight, true)
}
