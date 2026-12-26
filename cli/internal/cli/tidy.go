package cli

import (
	"bytes"
	"cmp"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// tidy stands between privatize and a terminal. It breaks a line that's too long for the window at a space, where the
// terminal would break it in the middle of a word, and it names privatize the way it has to be typed here. Full-screen
// drawing goes through as it is, and so does everything that's piped, or read by a program (tidyArgs).
type tidy struct {
	w     io.Writer
	width func() int
	self  string // what to type for privatize, when that's not "privatize"
}

// tidyArgs says whether a command's output is for reading: not JSON, a list to save or a shell's script.
func tidyArgs(args []string) bool {
	return !slices.ContainsFunc(args, func(s string) bool {
		return s == "--json" || s == "--print" || s == "completion" || s == completeCommand || s == "filter"
	})
}

func (t *tidy) Write(p []byte) (int, error) {
	if drawing(p) {
		return t.w.Write(p)
	}
	lines, w := strings.Split(string(p), "\n"), t.width()
	for i, l := range lines {
		if t.self != "" {
			l = typedCommand.ReplaceAllStringFunc(l, func(m string) string { return strings.Replace(m, "privatize", t.self, 1) })
		}
		lines[i] = breakLine(l, w)
	}
	if _, err := io.WriteString(t.w, strings.Join(lines, "\n")); err != nil {
		return 0, err
	}
	return len(p), nil
}

// drawing says whether p moves the cursor: anything but text and its colours.
func drawing(p []byte) bool {
	if bytes.ContainsAny(p, "\r\b") {
		return true
	}
	for i := bytes.IndexByte(p, 0x1b); i >= 0 && i < len(p); {
		if i+1 >= len(p) || p[i+1] != '[' {
			return true
		}
		j := i + 2
		for j < len(p) && (p[j] < 0x40 || p[j] > 0x7e) {
			j++
		}
		if j >= len(p) || p[j] != 'm' {
			return true
		}
		next := bytes.IndexByte(p[j:], 0x1b)
		if next < 0 {
			return false
		}
		i = j + next
	}
	return false
}

// breakLine breaks l at spaces into lines no wider than width. What follows starts under the text it belongs to: past
// a mark like ●, or under the last column of a list.
func breakLine(l string, width int) string {
	if width < 20 || visibleLen(l) <= width || strings.HasPrefix(l, "|") {
		return l
	}
	in := hang(l, width)
	var b strings.Builder
	at, space, atSpace := 0, -1, 0 // the column, where the last space is in b, and its column
	for i := 0; i < len(l); {
		if l[i] == 0x1b {
			j := i + 1
			for j < len(l) && l[j] != 'm' {
				j++
			}
			j = min(j+1, len(l))
			b.WriteString(l[i:j])
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(l[i:])
		if r == ' ' && at >= in {
			space, atSpace = b.Len(), at
		}
		b.WriteString(l[i : i+size])
		i += size
		if at++; at > width && r != ' ' && space >= 0 {
			s := b.String()
			b.Reset()
			b.WriteString(strings.TrimRight(s[:space], " ") + "\n" + strings.Repeat(" ", in) + s[space+1:])
			at, space = in+at-atSpace-1, -1
		}
	}
	return b.String()
}

func hang(l string, width int) int {
	plain := []rune(ansiCodes.ReplaceAllString(l, ""))
	in := 0
	for in < len(plain) && plain[in] == ' ' {
		in++
	}
	if in+1 < len(plain) && strings.ContainsRune("●○◉✓✗•-", plain[in]) && plain[in+1] == ' ' {
		in += 2
	}
	for i := in + 2; i < min(len(plain), width/2); i++ {
		if plain[i] != ' ' && plain[i-1] == ' ' && plain[i-2] == ' ' {
			in = i
		}
	}
	return min(in, width/2)
}

var ansiCodes = regexp.MustCompile("\x1b\\[[0-9;]*m")

// typedCommand finds privatize where it's followed by one of its commands, as in "run: privatize block on". The start of
// a message, "privatize block: …", isn't one.
var typedCommand *regexp.Regexp

func init() {
	names := []string{"help", "--help", "<command>"}
	for _, c := range commands {
		names = append(names, regexp.QuoteMeta(c.name))
	}
	slices.SortFunc(names, func(a, b string) int { return len(b) - len(a) })
	typedCommand = regexp.MustCompile(`(?:^|[^\w./\\-]|\x1b\[[0-9;]*m)privatize (?:` + strings.Join(names, "|") + `)(?:[^\w:-]|$)`)
}

// typedAs is what to type to run privatize from here: its name when the shell finds it by that. On Windows it's
// unzipped into a folder and run from there, which takes .\privatize.exe.
var typedAs = sync.OnceValue(func() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	if _, err := exec.LookPath("privatize"); err == nil {
		return ""
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if dir, err := os.Getwd(); err == nil && strings.EqualFold(filepath.Clean(dir), filepath.Dir(exe)) {
		return `.\` + filepath.Base(exe)
	}
	return quotedExe(exe)
})

// Typed is what to type for privatize on this computer.
func Typed() string { return cmp.Or(typedAs(), "privatize") }

// quotedExe is a program's full path as PowerShell runs it.
func quotedExe(exe string) string {
	if strings.ContainsAny(exe, " ()&'") {
		return `& "` + exe + `"`
	}
	return exe
}

// typedAsAdmin is typedAs for Terminal opened as administrator, which starts in another folder: the full path.
func typedAsAdmin() string {
	if t := typedAs(); t == "" || !strings.HasPrefix(t, `.\`) {
		return cmp.Or(t, "privatize")
	}
	exe, _ := os.Executable()
	return quotedExe(exe)
}
