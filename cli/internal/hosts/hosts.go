// Package hosts adds and removes privatize's block section in the system hosts file. Everything outside the section
// is the owner's and is kept byte for byte.
package hosts

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	begin = "# >>> privatize block"
	end   = "# <<< privatize block"
	// infoKey starts the line that says what's in the section, so status and update can read it back.
	infoKey = "# privatize-block"
)

// Info describes a block section.
type Info struct {
	Lists   string    // the data-collector lists' version
	Feed    string    // the scam feed's version, or "" when it isn't included
	Names   int       // how many names are blocked
	Updated time.Time // when the section was written
	Core    bool      // only the short core list (--core, and always on Windows)
	Compact bool      // the compact list: what a hosts file holds without slowing lookups (default on Mac and Linux)
	// OneLine writes only the IPv4 line for each name. macOS answers the IPv6 question from it too (measured), and
	// its hosts file costs grow with every line; Linux and Windows need both lines.
	OneLine bool
}

// DefaultPath is the system hosts file.
func DefaultPath() string {
	if runtime.GOOS == "windows" {
		root := os.Getenv("SystemRoot")
		if root == "" {
			root = `C:\Windows`
		}
		return filepath.Join(root, "System32", "drivers", "etc", "hosts")
	}
	return "/etc/hosts"
}

// Split finds the block section. before and after are everything else, unchanged; section is the section's lines
// including its first and last line. ok is false when there's no section.
func Split(content []byte) (before, section, after []byte, ok bool) {
	i := lineIndex(content, begin)
	if i < 0 {
		return content, nil, nil, false
	}
	rest := content[i:]
	j := lineIndex(rest, end)
	if j < 0 {
		// A section without its end line (someone cut it short): it ends after its last line of privatize's own,
		// so lines the owner added after it are kept.
		stop, off := 0, 0
		for off < len(rest) {
			k := bytes.IndexByte(rest[off:], '\n')
			next := len(rest)
			if k >= 0 {
				next = off + k + 1
			}
			line := strings.TrimRight(string(rest[off:next]), "\r\n")
			if off > 0 && !strings.HasPrefix(line, "0.0.0.0 ") && !strings.HasPrefix(line, ":: ") && !strings.HasPrefix(line, "# privatize-") {
				break
			}
			stop, off = next, next
		}
		return content[:i], rest[:stop], rest[stop:], true
	}
	stop := j + len(end)
	for stop < len(rest) && (rest[stop] == '\r' || rest[stop] == '\n') {
		if rest[stop] == '\n' {
			stop++
			break
		}
		stop++
	}
	return content[:i], rest[:stop], rest[stop:], true
}

// lineIndex is the offset of the first line that starts with prefix, or -1.
func lineIndex(b []byte, prefix string) int {
	for off := 0; off < len(b); {
		line := b[off:]
		if nl := bytes.IndexByte(line, '\n'); nl >= 0 {
			line = line[:nl]
		}
		if bytes.HasPrefix(bytes.TrimLeft(line, " \t\ufeff"), []byte(prefix)) {
			return off
		}
		off += len(line) + 1
	}
	return -1
}

// Read describes the section in content, if there is one.
func Read(content []byte) (Info, bool) {
	_, section, _, ok := Split(content)
	if !ok {
		return Info{}, false
	}
	var info Info
	for _, line := range strings.Split(string(section), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, infoKey+" ") {
			for _, f := range strings.Fields(strings.TrimPrefix(line, infoKey)) {
				k, v, _ := strings.Cut(f, "=")
				switch k {
				case "lists":
					info.Lists = v
				case "feed":
					if v != "none" {
						info.Feed = v
					}
				case "names":
					info.Names, _ = strconv.Atoi(v)
				case "updated":
					info.Updated, _ = time.Parse(time.RFC3339, v)
				case "set":
					info.Core = v == "core"
					info.Compact = v == "compact"
				}
			}
		}
	}
	return info, true
}

// Names lists the names a section blocks, in order.
func Names(content []byte) []string {
	_, section, _, _ := Split(content)
	var names []string
	for _, line := range strings.Split(string(section), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "0.0.0.0" {
			names = append(names, f[1])
		}
	}
	return names
}

// HasIPv6Lines says whether the section writes an IPv6 line for its names.
func HasIPv6Lines(content []byte) bool {
	_, section, _, _ := Split(content)
	return bytes.Contains(section, []byte("\n:: "))
}

// Taken lists the names the owner's own lines (outside the section) already map, so the section leaves them alone.
func Taken(content []byte) map[string]bool {
	before, _, after, _ := Split(content)
	taken := map[string]bool{}
	for _, part := range [][]byte{before, after} {
		for _, line := range strings.Split(string(part), "\n") {
			if i := strings.IndexByte(line, '#'); i >= 0 {
				line = line[:i]
			}
			f := strings.Fields(line)
			for _, name := range f[min(1, len(f)):] {
				taken[strings.ToLower(strings.TrimSuffix(name, "."))] = true
			}
		}
	}
	return taken
}

// Section renders a block section for names (sorted, without duplicates), in the file's line endings.
func Section(names []string, info Info, crlf bool) []byte {
	names = append([]string(nil), names...)
	sort.Strings(names)
	var b bytes.Buffer
	nl := "\n"
	if crlf {
		nl = "\r\n"
	}
	feed := info.Feed
	if feed == "" {
		feed = "none"
	}
	unique := 0
	for i, n := range names {
		if i == 0 || n != names[i-1] {
			unique++
		}
	}
	fmt.Fprintf(&b, "%s: added by privatize (https://privatize.app). Undo with: privatize block off%s", begin, nl)
	set := "full"
	if info.Core {
		set = "core"
	}
	if info.Compact {
		set = "compact"
	}
	fmt.Fprintf(&b, "%s lists=%s feed=%s set=%s names=%d updated=%s%s", infoKey, info.Lists, feed, set, unique, info.Updated.UTC().Format(time.RFC3339), nl)
	for i, n := range names {
		if i > 0 && n == names[i-1] {
			continue
		}
		// Both families: with only the IPv4 line, a lookup for an IPv6 address goes on to DNS and gets the real one.
		b.WriteString("0.0.0.0 " + n + nl)
		if !info.OneLine {
			b.WriteString(":: " + n + nl)
		}
	}
	b.WriteString(end)
	b.WriteString(nl)
	return b.Bytes()
}

// learnedKey starts a line naming an address that live found on this computer and blocked. Kept as comments, so
// on and update can carry them over and the address lines stay plain.
const learnedKey = "# privatize-learned "

// Learned lists the addresses live added to the section on this computer.
func Learned(content []byte) []string {
	_, section, _, _ := Split(content)
	var out []string
	for _, line := range strings.Split(string(section), "\n") {
		if h, ok := strings.CutPrefix(strings.TrimSpace(line), strings.TrimSpace(learnedKey)+" "); ok && h != "" {
			out = append(out, strings.TrimSpace(h))
		}
	}
	return out
}

// SectionLearned is Section, with the learned addresses (which must be among names) noted so they're kept.
func SectionLearned(names, learned []string, info Info, crlf bool) []byte {
	b := Section(names, info, crlf)
	if len(learned) == 0 {
		return b
	}
	nl := "\n"
	if crlf {
		nl = "\r\n"
	}
	learned = append([]string(nil), learned...)
	sort.Strings(learned)
	var notes strings.Builder
	for i, h := range learned {
		if i == 0 || h != learned[i-1] {
			notes.WriteString(learnedKey + h + nl)
		}
	}
	i := bytes.LastIndex(b, []byte(end))
	return append(append(append([]byte(nil), b[:i]...), notes.String()...), b[i:]...)
}

// Replace puts section in place of the old one, or at the end. A nil section removes it.
func Replace(content, section []byte) []byte {
	before, _, after, ok := Split(content)
	var out bytes.Buffer
	out.Write(before)
	if !ok && len(section) > 0 && len(before) > 0 && before[len(before)-1] != '\n' {
		if UsesCRLF(content) {
			out.WriteString("\r\n")
		} else {
			out.WriteByte('\n')
		}
	}
	out.Write(section)
	out.Write(after)
	return out.Bytes()
}

// UsesCRLF says whether the file's lines end in CRLF (Windows), so added lines match.
func UsesCRLF(content []byte) bool {
	if i := bytes.IndexByte(content, '\n'); i > 0 {
		return content[i-1] == '\r'
	}
	return runtime.GOOS == "windows"
}

// ErrPermission is returned when the hosts file can't be written without an administrator.
var ErrPermission = errors.New("changing the hosts file needs an administrator")

// Write saves content to path. The first time, it keeps a copy of the original next to it (path + ".privatize-backup").
// On a Mac and Linux it replaces the file in one step, keeping its owner and permissions; on Windows it writes in place.
func Write(path string, content []byte) error {
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return permission(err)
	}
	fi, statErr := os.Stat(path)
	mode := os.FileMode(0o644)
	if statErr == nil {
		mode = fi.Mode().Perm()
	}
	backup := path + ".privatize-backup"
	if err == nil {
		if _, e := os.Stat(backup); errors.Is(e, os.ErrNotExist) {
			if _, _, _, had := Split(old); !had {
				if e := os.WriteFile(backup, old, mode); e != nil {
					return permission(e)
				}
			}
		}
	}
	// On Windows the file is written in place: replacing it would drop its own permissions (ACL), and the DNS Client
	// service often holds it open.
	if runtime.GOOS != "windows" {
		if tmp, err := os.CreateTemp(filepath.Dir(path), ".hosts.privatize.*"); err == nil {
			if replace(tmp, path, content, mode, fi, statErr == nil) {
				return nil
			}
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return permission(err)
	}
	if _, err := f.Write(content); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// replace writes content to tmp and renames it over path, keeping the old file's owner.
func replace(tmp *os.File, path string, content []byte, mode os.FileMode, fi os.FileInfo, hadFile bool) bool {
	name := tmp.Name()
	_, werr := tmp.Write(content)
	cerr := tmp.Close()
	if werr == nil && cerr == nil {
		_ = os.Chmod(name, mode)
		if hadFile {
			keepOwner(name, fi)
		}
		if os.Rename(name, path) == nil {
			return true
		}
	}
	os.Remove(name)
	return false
}

func permission(err error) error {
	if errors.Is(err, os.ErrPermission) {
		return ErrPermission
	}
	return err
}

// FlushDNS asks the system to forget cached answers, so the change applies at once. It's best effort.
// FlushNames is for a few names added while blocking is on. macOS's mDNSResponder notices the changed file by
// itself, so it isn't told to start over (that empties every cached address and makes every app look them up again,
// which a page full of lookups feels as the internet stalling); only the system's small directory cache is cleared.
func FlushNames() {
	run := func(name string, args ...string) { _ = exec.Command(name, args...).Run() }
	switch runtime.GOOS {
	case "darwin":
		run("dscacheutil", "-flushcache")
	case "windows":
		run("ipconfig", "/flushdns")
	}
}

func FlushDNS() {
	run := func(name string, args ...string) { _ = exec.Command(name, args...).Run() }
	switch runtime.GOOS {
	case "darwin":
		run("dscacheutil", "-flushcache")
		run("killall", "-HUP", "mDNSResponder")
	case "windows":
		run("ipconfig", "/flushdns")
	case "linux":
		if _, err := exec.LookPath("resolvectl"); err == nil {
			run("resolvectl", "flush-caches")
		}
	}
}
