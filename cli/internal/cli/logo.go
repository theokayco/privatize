package cli

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// The Privatize swirl in braille dots, three rows like the word, drawn from web/assets/swirl-lock.png (the
// swirl without the lock, its four arms).
var logoSwirl = [3]string{"⣠⠶⠶⣯⢳⡄", "⢣⡟⡁⢈⡼⢧", "⠘⢧⣻⠶⠶⠋"}

// The swirl comes up out of the dark into the Privatize blue (xterm 256 colours).
var logoFade = []int{17, 18, 19, 25, 26, 27, 33}

// The wordmark in thin lines, three rows per letter (box-drawing lines join up in every terminal).
var logoLetters = map[rune][3]string{
	'P': {"┏━┓", "┣━┛", "╹  "},
	'R': {"┏━┓", "┣┳┛", "╹┗╸"},
	'I': {"╻", "┃", "╹"},
	'V': {"╻  ╻", "╲  ╱", " ╲╱ "},
	'A': {"┏━┓", "┣━┫", "╹ ╹"},
	'T': {"╺┳╸", " ┃ ", " ╹ "},
	'Z': {"━━━", " ╱ ", "━━━"},
	'E': {"┏━╸", "┣╸ ", "┗━╸"},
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

// noLight is a glint off the logo: no light on it.
const noLight = -1000

// The word runs blue to cyan, left to right (xterm 256 colours).
var logoBlues = []int{27, 27, 33, 33, 39, 39, 45, 45, 51}

// logoMotion says whether the logo moves: in a colour terminal, unless PRIVATIZE_NO_MOTION is set.
func (a *App) logoMotion() bool {
	return a.Color && a.OutIsTTY && os.Getenv("PRIVATIZE_NO_MOTION") == "" && os.Getenv("CI") == ""
}

// logoFits says whether the wordmark fits the terminal.
func (a *App) logoFits() bool {
	w := a.termWidth()
	return w == 0 || w >= 46
}

func (a *App) termWidth() int {
	if a.Width > 0 {
		return a.Width
	}
	w, _ := terminalSize()
	return w
}

// lit colours one cell of the word, with the light at column glint.
func lit(c rune, x, width, glint int) string {
	if c == ' ' {
		return " "
	}
	switch d := glint - x; {
	case glint >= 0 && d >= 0 && d < 2:
		return "\x1b[1;97m" + string(c) + "\x1b[0m" // the light itself
	case glint >= 0 && d >= 2 && d < 5:
		return "\x1b[38;5;153m" + string(c) + "\x1b[0m" // just behind it
	}
	return fmt.Sprintf("\x1b[38;5;%dm%c\x1b[0m", logoBlues[x*len(logoBlues)/max(width, 1)], c)
}

// swirlRow is one row of the swirl in colour col, or lit as the light passes (glint counted from the word's
// first column; the swirl sits sw columns to its left).
func swirlRow(r, col, glint, sw int) string {
	var b strings.Builder
	for i, c := range []rune(logoSwirl[r]) {
		switch d := glint - (i - sw); {
		case glint >= -sw && d >= 0 && d < 2:
			b.WriteString("\x1b[1;97m" + string(c) + "\x1b[0m")
		case glint >= -sw && d >= 2 && d < 5:
			b.WriteString("\x1b[38;5;153m" + string(c) + "\x1b[0m")
		default:
			b.WriteString(fmt.Sprintf("\x1b[38;5;%dm%c\x1b[0m", col, c))
		}
	}
	return b.String()
}

// logoLines is the swirl and the word at one moment: the swirl in colour col, the word's columns before upTo,
// the light at glint.
func logoLines(col, upTo, glint int) []string {
	sw := len([]rune(logoSwirl[0])) + 3
	rows := logoRows("PRIVATIZE")
	width := len(rows[0])
	out := make([]string, 3)
	for r := 0; r < 3; r++ {
		var w strings.Builder
		for x := 0; x < width && x < upTo; x++ {
			w.WriteString(lit(rows[r][x], x, width, glint))
		}
		out[r] = swirlRow(r, col, glint, sw) + "   " + w.String()
	}
	return out
}

// animateLogo draws the logo, each line through wrap, and plays it: the swirl comes up, then a light runs across
// it and leaves the word behind. Still with PRIVATIZE_NO_MOTION.
func (a *App) animateLogo(wrap func(string) string) {
	width := len(logoRows("PRIVATIZE")[0])
	draw := func(col, upTo, glint int, again bool) {
		if again {
			fmt.Fprint(a.Out, "\x1b[3A")
		}
		for _, l := range logoLines(col, upTo, glint) {
			fmt.Fprint(a.Out, "\r\x1b[K"+wrap(l)+"\n")
		}
	}
	if !a.logoMotion() {
		draw(33, width, noLight, false)
		return
	}
	fmt.Fprint(a.Out, "\x1b[?25l")
	defer fmt.Fprint(a.Out, "\x1b[?25h")
	frame := 26 * time.Millisecond
	first := true
	for _, c := range logoFade { // the swirl comes up, the word not there yet
		draw(c, 0, noLight, !first)
		first = false
		time.Sleep(2 * frame)
	}
	sw := len([]rune(logoSwirl[0])) + 3
	for x := -sw; x <= width+5; x += 2 {
		draw(33, min(max(x, 0), width), x, true)
		time.Sleep(frame)
	}
	draw(33, width, noLight, true)
}

// showLogo prints the wordmark above the box the first time a run shows a menu, where the card doesn't fit. It
// says whether it printed it now, so the box under it needn't name Privatize again.
func (a *App) showLogo() bool {
	if a.logoShown || !a.Color || !a.logoFits() {
		return false
	}
	a.logoShown = true
	fmt.Fprintln(a.Out)
	a.animateLogo(func(l string) string { return "  " + l })
	return true
}
