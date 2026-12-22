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
	'V': {"█   █", " █ █ ", "  ▀  "},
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

// The Privatize swirl in braille dots, three rows like the word, drawn from web/assets/swirl-lock.png (the
// swirl without the lock, its four arms).
var logoSwirl = [3]string{"⣠⠶⠶⣯⢳⡄", "⢣⡟⡁⢈⡼⢧", "⠘⢧⣻⠶⠶⠋"}

// The swirl comes up out of the dark into the Privatize blue (xterm 256 colours).
var logoFade = []int{17, 18, 19, 25, 26, 27, 33}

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
	return w == 0 || w >= 46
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
		fmt.Fprint(a.Out, a.logoFrameAt(rows, 33, width, -1))
		return true
	}
	fmt.Fprint(a.Out, "\x1b[?25l")
	defer fmt.Fprint(a.Out, "\x1b[?25h")
	first := true
	draw := func(swirl, upTo, glint int) {
		if !first {
			fmt.Fprint(a.Out, "\x1b[3A")
		}
		first = false
		fmt.Fprint(a.Out, a.logoFrameAt(rows, swirl, upTo, glint))
	}
	frame := 28 * time.Millisecond
	for _, c := range logoFade { // the swirl comes up, the word not there yet
		draw(c, 0, -1)
		time.Sleep(2 * frame)
	}
	sw := len([]rune(logoSwirl[0])) + 2
	for x := -sw; x <= width+3; x += 2 { // a light runs across the swirl, then leaves the word behind it
		draw(33, min(max(x, 0), width), x)
		time.Sleep(frame)
	}
	draw(33, width, -1)
	return true
}

// logoFrameAt draws the swirl in colour swirl, then the wordmark's columns before upTo in blues across the word,
// with the light at column glint (counted from the word's first column; the swirl sits to the left of 0).
func (a *App) logoFrameAt(rows [3][]rune, swirl, upTo, glint int) string {
	width := len(rows[0])
	sw := len([]rune(logoSwirl[0])) + 2
	var b strings.Builder
	for r := 0; r < 3; r++ {
		b.WriteString("\r\x1b[K  ")
		for i, c := range []rune(logoSwirl[r]) {
			switch d := glint - (i - sw); {
			case glint >= -sw && d >= 0 && d < 2:
				b.WriteString("\x1b[1;97m" + string(c) + "\x1b[0m")
			case glint >= -sw && d >= 2 && d < 5:
				b.WriteString("\x1b[38;5;117m" + string(c) + "\x1b[0m")
			default:
				b.WriteString(fmt.Sprintf("\x1b[38;5;%dm%c\x1b[0m", swirl, c))
			}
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
