package cli

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// The wordmark, three rows of half blocks per letter. Every letter ends on the same baseline.
var logoLetters = map[rune][3]string{
	'P': {"█▀█", "█▀▀", "▀  "},
	'R': {"█▀█", "█▀▄", "▀ ▀"},
	'I': {"█", "█", "▀"},
	'V': {"█ █", "▀▄▀", " ▀ "},
	'A': {"▄▀▄", "█▀█", "▀ ▀"},
	'T': {"▀█▀", " █ ", " ▀ "},
	'Z': {"▀▀█", "▄▀ ", "▀▀▀"},
	'E': {"█▀▀", "█▀▀", "▀▀▀"},
}

// logoRows lays the wordmark out: three rows of runes, a space between letters.
func logoRows(word string) [3][]rune {
	var rows [3][]rune
	for i, c := range word {
		l := logoLetters[c]
		for r := 0; r < 3; r++ {
			if i > 0 {
				rows[r] = append(rows[r], ' ')
			}
			rows[r] = append(rows[r], []rune(l[r])...)
		}
	}
	return rows
}

// The blues the wordmark runs through, left to right (xterm 256 colours): deep to the Privatize blue to light.
var logoBlues = []int{25, 26, 27, 33, 33, 39, 39, 45}

// The swirl turning, then resting as the mark.
var logoSpin = []string{"◜", "◝", "◞", "◟", "◜", "◝", "◞", "◟"}

const logoMark = "◉"

// logoMotion says whether the logo moves: in a colour terminal, unless PRIVATIZE_NO_MOTION is set.
func (a *App) logoMotion() bool {
	return a.Color && a.OutIsTTY && os.Getenv("PRIVATIZE_NO_MOTION") == "" && os.Getenv("CI") == ""
}

// logoFits says whether the wordmark fits the terminal.
func (a *App) logoFits() bool {
	w, _ := terminalSize()
	if a.Width > 0 {
		w = a.Width
	}
	return w == 0 || w >= 40
}

// showLogo prints the wordmark the first time a run shows the menu: animated in a colour terminal, still with
// PRIVATIZE_NO_MOTION. It says whether it printed it now, so the box under it needn't name Privatize again.
func (a *App) showLogo() bool {
	if a.logoShown {
		return false
	}
	if !a.Color || !a.logoFits() {
		return false
	}
	a.logoShown = true
	rows := logoRows("PRIVATIZE")
	width := len(rows[0])
	fmt.Fprintln(a.Out)
	if !a.logoMotion() {
		fmt.Fprint(a.Out, a.logoFrame(rows, logoMark, width, -1))
		return true
	}
	fmt.Fprint(a.Out, "\x1b[?25l")
	defer fmt.Fprint(a.Out, "\x1b[?25h")
	first := true
	draw := func(mark string, upTo, glint int) {
		if !first {
			fmt.Fprint(a.Out, "\x1b[3A")
		}
		first = false
		fmt.Fprint(a.Out, a.logoFrameAt(rows, mark, upTo, glint))
	}
	frame := 28 * time.Millisecond
	for _, s := range logoSpin { // the swirl turns, the word not there yet
		draw(a.accent(s), 0, -1)
		time.Sleep(2 * frame)
	}
	for x := 0; x <= width+3; x += 2 { // a light runs across and leaves the word behind it
		draw(a.accent(logoMark), min(x, width), x)
		time.Sleep(frame)
	}
	draw(a.accent(logoMark), width, -1)
	return true
}

// logoFrame is the finished wordmark (upTo the whole width, no light).
func (a *App) logoFrame(rows [3][]rune, mark string, width, glint int) string {
	return a.logoFrameAt(rows, a.accent(mark), width, glint)
}

// logoFrameAt draws the wordmark's columns before upTo, in blues across the word, with the light at column glint.
func (a *App) logoFrameAt(rows [3][]rune, mark string, upTo, glint int) string {
	width := len(rows[0])
	var b strings.Builder
	for r := 0; r < 3; r++ {
		b.WriteString("\r\x1b[K  ")
		if r == 1 {
			b.WriteString(mark)
		} else {
			b.WriteString(" ")
		}
		b.WriteString("  ")
		for x := 0; x < width && x < upTo; x++ {
			c := rows[r][x]
			if c == ' ' {
				b.WriteRune(' ')
				continue
			}
			switch d := glint - x; {
			case glint >= 0 && d >= 0 && d < 2:
				b.WriteString("\x1b[1;97m" + string(c) + "\x1b[0m") // the light itself
			case glint >= 0 && d >= 2 && d < 5:
				b.WriteString("\x1b[38;5;117m" + string(c) + "\x1b[0m") // just behind it
			default:
				b.WriteString(fmt.Sprintf("\x1b[38;5;%dm%c\x1b[0m", logoBlues[x*len(logoBlues)/width], c))
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}
