package hosts

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSectionRoundTrip(t *testing.T) {
	for _, crlf := range []bool{false, true} {
		nl := "\n"
		if crlf {
			nl = "\r\n"
		}
		orig := []byte("127.0.0.1 localhost" + nl + "10.0.0.5 mine.example # kept" + nl + "# a comment" + nl)
		info := Info{Lists: "2026-12-14", Feed: "f7", Updated: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)}
		sec := Section([]string{"b.example", "a.example", "b.example"}, info, crlf)
		withBlock := Replace(orig, sec)
		if !bytes.HasPrefix(withBlock, orig) {
			t.Fatal("the owner's lines changed")
		}
		if crlf && bytes.Contains(bytes.ReplaceAll(withBlock, []byte("\r\n"), nil), []byte("\n")) {
			t.Fatal("mixed line endings in a CRLF file")
		}
		got, ok := Read(withBlock)
		if !ok || got.Names != 2 || got.Lists != "2026-12-14" || got.Feed != "f7" || !got.Updated.Equal(info.Updated) {
			t.Fatalf("%+v %v", got, ok)
		}
		if !strings.Contains(string(withBlock), "0.0.0.0 a.example"+nl+":: a.example"+nl+"0.0.0.0 b.example"+nl+":: b.example"+nl) {
			t.Fatalf("names not sorted and unique:\n%s", withBlock)
		}
		// Updating replaces the section in place; removing it gives back the original file exactly.
		again := Replace(withBlock, Section([]string{"c.example"}, Info{Lists: "x"}, crlf))
		if n := strings.Count(string(again), begin); n != 1 || strings.Contains(string(again), "a.example") {
			t.Fatalf("update left %d sections:\n%s", n, again)
		}
		if back := Replace(again, nil); !bytes.Equal(back, orig) {
			t.Fatalf("off didn't restore the file:\n%q\n%q", back, orig)
		}
	}
}

func TestOwnersLinesAroundTheSection(t *testing.T) {
	// The owner added lines after ours; they survive an update and removal. A file without a final newline gets one
	// before the section.
	file := []byte("127.0.0.1 localhost")
	sep := "\n" // a file with no line break yet gets the system's own
	if runtime.GOOS == "windows" {
		sep = "\r\n"
	}
	with := Replace(file, Section([]string{"x.example"}, Info{}, false))
	if !bytes.HasPrefix(with, []byte("127.0.0.1 localhost"+sep+"# >>> privatize block")) {
		t.Fatalf("%q", with)
	}
	with = append(with, []byte("192.168.1.2 nas.local\n")...)
	if got := Replace(with, nil); string(got) != "127.0.0.1 localhost"+sep+"192.168.1.2 nas.local\n" {
		t.Fatalf("%q", got)
	}
	taken := Taken(with)
	if !taken["nas.local"] || !taken["localhost"] || taken["x.example"] || taken["127.0.0.1"] {
		t.Fatalf("%v", taken)
	}
	// A section cut short (no end line) is still found and removed.
	cut := []byte("127.0.0.1 localhost\n# >>> privatize block\n0.0.0.0 a.example\n")
	if got := Replace(cut, nil); string(got) != "127.0.0.1 localhost\n" {
		t.Fatalf("%q", got)
	}
	if _, ok := Read([]byte("127.0.0.1 localhost\n")); ok {
		t.Fatal("found a section that isn't there")
	}
}

func TestWriteKeepsABackupOnce(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "hosts")
	orig := []byte("127.0.0.1 localhost\n")
	if err := os.WriteFile(p, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Write(p, Replace(orig, Section([]string{"a.example"}, Info{}, false))); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p + ".privatize-backup")
	if !bytes.Equal(b, orig) {
		t.Fatalf("backup: %q", b)
	}
	cur, _ := os.ReadFile(p)
	if err := Write(p, Replace(cur, Section([]string{"b.example"}, Info{}, false))); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p + ".privatize-backup"); !bytes.Equal(b, orig) {
		t.Fatal("the backup was overwritten with a blocked file")
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o644 && runtime.GOOS != "windows" {
		t.Fatalf("mode %v", fi.Mode())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("left files behind: %v", entries)
	}
}

func TestLearnedAddressesAreKept(t *testing.T) {
	info := Info{Lists: "2026-12-14", Updated: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)}
	section := SectionLearned([]string{"a.example.com", "metrics.site.com"}, []string{"metrics.site.com"}, info, false)
	content := Replace([]byte("127.0.0.1 localhost\n"), section)
	if got := Learned(content); len(got) != 1 || got[0] != "metrics.site.com" {
		t.Errorf("Learned = %v", got)
	}
	if got := Names(content); len(got) != 2 {
		t.Errorf("Names = %v", got)
	}
	if info, ok := Read(content); !ok || info.Names != 2 {
		t.Errorf("Read = %+v %v", info, ok)
	}
	if off := Replace(content, nil); string(off) != "127.0.0.1 localhost\n" {
		t.Errorf("off left %q", off)
	}
	if got := Learned([]byte("# privatize-learned outside.example.com\n")); len(got) != 0 {
		t.Errorf("a line outside the section counts: %v", got)
	}
}

// A section that lost its end line ends after its last line of privatize's own: the owner's lines after it stay.
func TestSplitWithoutEndLine(t *testing.T) {
	c := []byte("127.0.0.1 localhost\n" + begin + ": added by privatize\n" + infoKey + " lists=x feed=none set=compact names=1 updated=2026-12-21T00:00:00Z\n0.0.0.0 x.doubleclick.net\n192.168.1.5 printer.local\n")
	before, section, after, ok := Split(c)
	if !ok || string(before) != "127.0.0.1 localhost\n" || string(after) != "192.168.1.5 printer.local\n" || !strings.Contains(string(section), "doubleclick") {
		t.Fatalf("before %q\nsection %q\nafter %q", before, section, after)
	}
}
