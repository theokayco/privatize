// Package data holds the offline snapshot and the SDK map, built into the binary, and the newer snapshot
// `privatize update-data` may have downloaded.
package data

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/theokayco/privatize/cli/internal/config"
	"github.com/theokayco/privatize/cli/internal/lookup"
)

//go:embed privatize-snapshot.json.gz
var snapshotGz []byte

//go:embed sdks.json
var sdksJSON []byte

//go:embed snapshot-meta.json
var metaJSON []byte

//go:embed core.txt
var coreTxt string

// subdomainsGz is made by tools/subhosts: addresses under our data-collector domains, one by one, from 1Hosts (MPL-2.0).
//
//go:embed subdomains.txt.gz
var subdomainsGz []byte

// Meta describes a snapshot without loading it.
type Meta struct {
	Format      int             `json:"format"`
	ListVersion string          `json:"list_version"`
	MapVersion  string          `json:"map_version"`
	UpdatedAt   string          `json:"updated_at"`
	Sources     []lookup.Source `json:"sources"`
	License     string          `json:"license"`
	Companies   int             `json:"companies"`
	SDKs        int             `json:"sdks"`
	ListSizes   map[string]int  `json:"list_sizes"`
	// Origin is "built in" or "downloaded"; Path is set for a downloaded snapshot.
	Origin string `json:"origin"`
	Path   string `json:"path,omitempty"`
}

// Embedded is the built-in snapshot's description.
func Embedded() Meta {
	var m Meta
	_ = json.Unmarshal(metaJSON, &m)
	m.Origin = "built in"
	return m
}

// EmbeddedGzip is the built-in snapshot, gzip-compressed.
func EmbeddedGzip() []byte { return snapshotGz }

// DownloadedPaths are where update-data stores a snapshot and its description.
func DownloadedPaths() (snap, meta string, err error) {
	d, err := config.Dir()
	if err != nil {
		return "", "", err
	}
	if u := config.SudoUserDir(); u != "" { // under sudo: the lists the user downloaded, not root's
		if _, err := os.Stat(filepath.Join(u, "privatize-snapshot.json.gz")); err == nil {
			d = u
		}
	}
	return filepath.Join(d, "privatize-snapshot.json.gz"), filepath.Join(d, "snapshot-meta.json"), nil
}

// Downloaded describes the downloaded snapshot, if there is one.
func Downloaded() (Meta, bool) {
	snap, metaPath, err := DownloadedPaths()
	if err != nil {
		return Meta{}, false
	}
	b, err := os.ReadFile(metaPath)
	if err != nil {
		return Meta{}, false
	}
	var m Meta
	if json.Unmarshal(b, &m) != nil {
		return Meta{}, false
	}
	if _, err := os.Stat(snap); err != nil {
		return Meta{}, false
	}
	m.Origin, m.Path = "downloaded", snap
	return m, true
}

// Newer says whether a is newer than b (by updated_at, then list_version; both are ISO dates).
func Newer(a, b Meta) bool {
	if a.UpdatedAt != b.UpdatedAt {
		return a.UpdatedAt > b.UpdatedAt
	}
	return a.ListVersion > b.ListVersion
}

// Current is the snapshot later runs use: the newer of the built-in and the downloaded one.
func Current() Meta {
	e := Embedded()
	if d, ok := Downloaded(); ok && Newer(d, e) {
		return d
	}
	return e
}

var (
	loadOnce sync.Once
	loaded   *lookup.Index
	loadMeta Meta
	loadErr  error
)

// Index loads the current snapshot once. A downloaded snapshot that fails to load falls back to the built-in one.
func Index() (*lookup.Index, Meta, error) {
	loadOnce.Do(func() {
		m := Current()
		if m.Origin == "downloaded" {
			if b, err := os.ReadFile(m.Path); err == nil {
				if s, err := ParseGzip(b); err == nil {
					loaded, loadMeta = lookup.FromSnapshot(s), m
					return
				}
			}
			m = Embedded()
		}
		s, err := ParseGzip(snapshotGz)
		if err != nil {
			loadErr = fmt.Errorf("the built-in snapshot doesn't load: %w", err)
			return
		}
		loaded, loadMeta = lookup.FromSnapshot(s), m
	})
	return loaded, loadMeta, loadErr
}

// ParseGzip parses and checks a gzip-compressed snapshot.
func ParseGzip(gz []byte) (*lookup.Snapshot, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, errors.New("not a gzip file")
	}
	raw, err := io.ReadAll(io.LimitReader(zr, 512<<20))
	if err != nil {
		return nil, errors.New("the file is damaged")
	}
	var s lookup.Snapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, errors.New("the snapshot isn't valid JSON")
	}
	if s.ListVersion == "" || s.UpdatedAt == "" || len(s.Companies) == 0 || len(s.Lists["data-collectors"]) == 0 || len(s.Roles) == 0 {
		return nil, errors.New("the snapshot is missing list_version, updated_at, companies, roles or lists")
	}
	return &s, nil
}

// MetaOf describes a parsed snapshot.
func MetaOf(s *lookup.Snapshot) Meta {
	sizes := map[string]int{}
	for k, v := range s.Lists {
		sizes[k] = len(v)
	}
	return Meta{Format: s.Format, ListVersion: s.ListVersion, MapVersion: s.MapVersion, UpdatedAt: s.UpdatedAt,
		Sources: s.Sources, License: s.License, Companies: len(s.Companies), ListSizes: sizes, SDKs: Embedded().SDKs}
}

// ---------------------------------------------------------------------------------------------------------------
// SDK map

// Hints are what an SDK of a role usually means for a store privacy form.
type Hints struct {
	Apple struct {
		Types    []string `json:"types"`
		Purposes []string `json:"purposes"`
		Tracking bool     `json:"tracking"`
	} `json:"apple"`
	Google struct {
		Types    []string `json:"types"`
		Purposes []string `json:"purposes"`
		Shared   bool     `json:"shared"`
	} `json:"google"`
}

// SDK is one tracking SDK. Packages maps an ecosystem ("npm", "cocoapods", "swiftpm", "gradle", "pub", "pypi") to
// package names; Maybe holds names that only may include it (a general package like "firebase").
type SDK struct {
	ID       string
	Company  string
	Name     string
	Packages map[string][]string
	Maybe    map[string][]string
}

// SDKMap is sdks.json.
type SDKMap struct {
	ListVersion string           `json:"list_version"`
	UpdatedAt   string           `json:"updated_at"`
	Sources     []lookup.Source  `json:"sources"`
	License     string           `json:"license"`
	HintsByRole map[string]Hints `json:"hints_by_role"`
	SDKs        []SDK            `json:"-"`
}

// SDKs parses the built-in SDK map.
func SDKs() (*SDKMap, error) {
	var m SDKMap
	if err := json.Unmarshal(sdksJSON, &m); err != nil {
		return nil, err
	}
	var raw struct {
		SDKs []map[string]json.RawMessage `json:"sdks"`
	}
	if err := json.Unmarshal(sdksJSON, &raw); err != nil {
		return nil, err
	}
	for _, r := range raw.SDKs {
		s := SDK{Packages: map[string][]string{}, Maybe: map[string][]string{}}
		for k, v := range r {
			switch k {
			case "id":
				_ = json.Unmarshal(v, &s.ID)
			case "company":
				_ = json.Unmarshal(v, &s.Company)
			case "name":
				_ = json.Unmarshal(v, &s.Name)
			default:
				var names []string
				if json.Unmarshal(v, &names) != nil {
					continue
				}
				if eco, ok := cutSuffix(k, "_maybe"); ok {
					s.Maybe[eco] = names
				} else {
					s.Packages[k] = names
				}
			}
		}
		m.SDKs = append(m.SDKs, s)
	}
	return &m, nil
}

func cutSuffix(s, suffix string) (string, bool) {
	if len(s) > len(suffix) && s[len(s)-len(suffix):] == suffix {
		return s[:len(s)-len(suffix)], true
	}
	return s, false
}

// Snapshot loads the current snapshot's lists in full (for `privatize block`), the newer of the built-in and the
// downloaded one, falling back to the built-in one if the downloaded file doesn't load.
func Snapshot() (*lookup.Snapshot, Meta, error) {
	m := Current()
	if m.Origin == "downloaded" {
		if b, err := os.ReadFile(m.Path); err == nil {
			if s, err := ParseGzip(b); err == nil {
				return s, m, nil
			}
		}
		m = Embedded()
	}
	s, err := ParseGzip(snapshotGz)
	if err != nil {
		return nil, m, fmt.Errorf("the built-in snapshot doesn't load: %w", err)
	}
	return s, m, nil
}

// Core is the short list for `privatize block --core` and Windows (written by tools/wincore).
// Subdomains lists addresses under the data-collectors list's domains, spelled out, since a hosts file blocks only
// exact addresses. Built from 1Hosts Lite (MPL-2.0); see tools/subhosts.
func Subdomains() []string {
	z, err := gzip.NewReader(bytes.NewReader(subdomainsGz))
	if err != nil {
		return nil
	}
	b, err := io.ReadAll(z)
	if err != nil {
		return nil
	}
	var names []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			names = append(names, l)
		}
	}
	return names
}

// compactGz is made by tools/compactlist: the names that matter most, as many as a hosts file holds well.
//
//go:embed compact.txt.gz
var compactGz []byte

// Compact lists the names `privatize block` writes on a Mac and on Linux. See tools/compactlist for why there are
// fewer.
func Compact() []string { return gzLines(compactGz) }

func gzLines(gz []byte) []string {
	z, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil
	}
	b, err := io.ReadAll(z)
	if err != nil {
		return nil
	}
	var names []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			names = append(names, l)
		}
	}
	return names
}

func Core() []string {
	var names []string
	for _, l := range strings.Split(coreTxt, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			names = append(names, l)
		}
	}
	return names
}
