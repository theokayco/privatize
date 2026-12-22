package filter

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Allowed is the sites someone unblocked: each name (and every address under it) with when it's blocked again, in
// Unix seconds, or 0 for never. It's kept next to the filter's folder, so it outlasts block off and on, and the
// hosts file uses it too.
type Allowed map[string]int64

// AllowedPath is where the unblocked sites are kept. Only an administrator can change it.
func AllowedPath() string {
	if AllowedFile != "" {
		return AllowedFile
	}
	return filepath.Join(filepath.Dir(Dir()), "allowed.json")
}

// AllowedFile replaces AllowedPath, for tests.
var AllowedFile string

// LoadAllowed reads the unblocked sites, leaving out those whose time is up.
func LoadAllowed() Allowed {
	a := Allowed{}
	b, err := os.ReadFile(AllowedPath())
	if err != nil {
		return a
	}
	var file struct {
		Sites map[string]int64 `json:"sites"`
	}
	if json.Unmarshal(b, &file) != nil {
		return a
	}
	now := time.Now().Unix()
	for name, until := range file.Sites {
		if n := clean(name); n != "" && (until == 0 || until > now) {
			a[n] = until
		}
	}
	return a
}

// SaveAllowed writes the unblocked sites, leaving out those whose time is up.
func SaveAllowed(a Allowed) error {
	if err := os.MkdirAll(filepath.Dir(AllowedPath()), 0o755); err != nil {
		return err
	}
	now := time.Now().Unix()
	sites := map[string]int64{}
	for name, until := range a {
		if until == 0 || until > now {
			sites[name] = until
		}
	}
	b, err := json.MarshalIndent(struct {
		Sites map[string]int64 `json:"sites"`
	}{sites}, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(AllowedPath(), append(b, '\n'), 0o644)
}

// Until says until when name is unblocked: ok is false when it isn't, until 0 means always. A site unblocked
// covers every address under it (unblocking example.com unblocks www.example.com).
func (a Allowed) Until(name string, now time.Time) (until int64, ok bool) {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	for s := name; s != ""; {
		if u, found := a[s]; found && (u == 0 || u > now.Unix()) {
			return u, true
		}
		i := strings.IndexByte(s, '.')
		if i < 0 {
			break
		}
		s = s[i+1:]
		if !strings.Contains(s, ".") { // never a whole top-level domain
			break
		}
	}
	return 0, false
}

// Names lists the unblocked sites, the ones blocked again soonest first, then those unblocked for good.
func (a Allowed) Names() []string {
	var out []string
	for n := range a {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool {
		ui, uj := a[out[i]], a[out[j]]
		if (ui == 0) != (uj == 0) {
			return uj == 0
		}
		if ui != uj {
			return ui < uj
		}
		return out[i] < out[j]
	})
	return out
}

// CleanName is a name as the filter keeps it (lower case, no trailing dot or scheme), or "" if it isn't one.
func CleanName(raw string) string {
	raw = strings.TrimSpace(strings.ToLower(raw))
	for _, p := range []string{"https://", "http://"} {
		raw = strings.TrimPrefix(raw, p)
	}
	if i := strings.IndexAny(raw, "/?#:"); i >= 0 {
		raw = raw[:i]
	}
	raw = strings.TrimPrefix(raw, "*.")
	n := clean(raw)
	if !strings.Contains(n, ".") {
		return ""
	}
	for _, r := range n {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_') {
			return ""
		}
	}
	return n
}

// Recent is a name the filter blocked lately, kept in memory only (never written down), for "Unblock a site".
type Recent struct {
	Name  string `json:"n"`
	Why   string `json:"why,omitempty"`
	Last  int64  `json:"t"` // Unix milliseconds
	Times int    `json:"x"`
}

// recentBlocks keeps the last names blocked, newest first.
type recentBlocks struct {
	mu   sync.Mutex
	list []Recent
}

const recentKeep = 200

func (r *recentBlocks) note(name, why string, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	times := 0
	for i, e := range r.list {
		if e.Name == name {
			times = e.Times
			r.list = append(r.list[:i], r.list[i+1:]...)
			break
		}
	}
	r.list = append([]Recent{{Name: name, Why: why, Last: now.UnixMilli(), Times: times + 1}}, r.list...)
	if len(r.list) > recentKeep {
		r.list = r.list[:recentKeep]
	}
}

func (r *recentBlocks) get() []Recent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Recent(nil), r.list...)
}

func (r *recentBlocks) forget(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := r.list[:0]
	for _, e := range r.list {
		if e.Name != name && !strings.HasSuffix(e.Name, "."+name) {
			kept = append(kept, e)
		}
	}
	r.list = kept
}
