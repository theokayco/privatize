// Package audit finds tracking SDKs and data-collector addresses in an app or web project: dependency files for
// npm, CocoaPods, Swift Package Manager, Gradle, Python and Flutter, plus addresses in source and HTML. It works
// offline from the SDK map and the snapshot.
package audit

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/lookup"
)

// Package is one dependency named in a file.
type Package struct {
	Ecosystem string // npm, cocoapods, swiftpm, gradle, pypi, pub
	Name      string
	File      string // relative to the project
}

// Found is where an SDK showed up.
type Found struct {
	File      string `json:"file"`
	Package   string `json:"package"`
	Ecosystem string `json:"ecosystem"`
}

// StoreHints are what an SDK of this kind usually means for the store privacy forms.
type StoreHints struct {
	AppleTypes     []string `json:"apple_data_types"`
	ApplePurposes  []string `json:"apple_purposes"`
	AppleTracking  bool     `json:"apple_tracking"`
	GoogleTypes    []string `json:"google_data_types"`
	GooglePurposes []string `json:"google_purposes"`
	GoogleShared   bool     `json:"google_shared"`
}

// SDKFinding is one tracking SDK in the project.
type SDKFinding struct {
	SDK           string      `json:"sdk"`
	Name          string      `json:"name"`
	CompanyID     string      `json:"company_id"`
	Company       string      `json:"company"`
	Role          string      `json:"role"`
	RoleLabel     string      `json:"role_label"`
	Risk          *string     `json:"risk"`
	DataCollector bool        `json:"data_collector"`
	Certainty     string      `json:"certainty"` // "found" or "may include"
	FoundIn       []Found     `json:"found_in"`
	Hints         *StoreHints `json:"hints"`
}

// HostFinding is a data-collector address written in source or HTML.
type HostFinding struct {
	Host      string   `json:"host"`
	CompanyID *string  `json:"company_id"`
	Company   string   `json:"company"`
	Role      string   `json:"role"`
	RoleLabel string   `json:"role_label"`
	Risk      *string  `json:"risk"`
	Kind      string   `json:"kind"`
	Count     int      `json:"count"`
	Where     []string `json:"where"` // file:line, the first few
}

// Report is the audit result.
type Report struct {
	Object           string          `json:"object"`
	Dir              string          `json:"dir"`
	FilesRead        []string        `json:"dependency_files"`
	SourceFiles      int             `json:"source_files_read"`
	SDKs             []SDKFinding    `json:"sdks"`
	Hosts            []HostFinding   `json:"hosts"`
	DataCollectors   int             `json:"data_collectors"`
	AppleLabel       LabelSummary    `json:"apple_privacy_label"`
	GoogleDataSafety LabelSummary    `json:"google_data_safety"`
	ListVersion      string          `json:"list_version"`
	UpdatedAt        string          `json:"updated_at"`
	Sources          []lookup.Source `json:"sources"`
	Note             string          `json:"note"`
}

// LabelSummary gathers the hints of every certain finding.
type LabelSummary struct {
	DataTypes []string `json:"data_types"`
	Purposes  []string `json:"purposes"`
	// Tracking (Apple) or Shared (Google): at least one SDK usually means "yes".
	Flag bool `json:"tracking_or_shared"`
}

var skipDirs = map[string]bool{
	"node_modules": true, ".git": true, "Pods": true, "vendor": true, "build": true, "dist": true, ".next": true,
	".nuxt": true, ".build": true, "DerivedData": true, "Carthage": true, ".gradle": true, "target": true,
	"venv": true, ".venv": true, "__pycache__": true, ".dart_tool": true, ".svelte-kit": true, "coverage": true,
	".idea": true, ".swiftpm": true, "out": true, ".output": true, ".turbo": true, ".cache": true,
}

var sourceExts = map[string]bool{
	".html": true, ".htm": true, ".js": true, ".jsx": true, ".ts": true, ".tsx": true, ".mjs": true, ".cjs": true,
	".vue": true, ".svelte": true, ".astro": true, ".php": true, ".erb": true, ".ejs": true, ".hbs": true,
	".liquid": true, ".swift": true, ".kt": true, ".kts": true, ".java": true, ".m": true, ".mm": true,
	".dart": true, ".py": true, ".rb": true, ".go": true, ".xml": true, ".plist": true, ".md": false,
}

// Run audits a project folder.
func Run(dir string, ix *lookup.Index, sdks *data.SDKMap) (*Report, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if fi, err := os.Stat(abs); err != nil {
		return nil, err
	} else if !fi.IsDir() {
		return nil, &os.PathError{Op: "audit", Path: dir, Err: errNotDir}
	}
	rep := &Report{Object: "audit", Dir: dir, FilesRead: []string{}, SDKs: []SDKFinding{}, Hosts: []HostFinding{},
		ListVersion: ix.ListVersion, UpdatedAt: ix.UpdatedAt, Sources: ix.Sources,
		Note: "Hints, not legal advice: check what each SDK actually collects in your app and how you configured it."}
	var pkgs []Package
	hosts := map[string]*HostFinding{}
	err = filepath.WalkDir(abs, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable folder: skip it
		}
		if d.IsDir() {
			if path != abs && (skipDirs[d.Name()] || strings.HasSuffix(d.Name(), ".xcassets")) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(abs, path)
		rel = filepath.ToSlash(rel)
		name := d.Name()
		if parse := parserFor(name, rel); parse != nil {
			b, err := readSmall(path, 64<<20)
			if err != nil {
				return nil
			}
			rep.FilesRead = append(rep.FilesRead, rel)
			for _, p := range parse(b) {
				p.File = rel
				pkgs = append(pkgs, p)
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if sourceExts[ext] {
			if info, err := d.Info(); err != nil || info.Size() > 2<<20 {
				return nil
			}
			rep.SourceFiles++
			scanSource(path, rel, ix, hosts)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	rep.SDKs = matchSDKs(pkgs, ix, sdks)
	for _, h := range hosts {
		rep.Hosts = append(rep.Hosts, *h)
	}
	sort.Slice(rep.Hosts, func(i, j int) bool {
		if rep.Hosts[i].Company != rep.Hosts[j].Company {
			return rep.Hosts[i].Company < rep.Hosts[j].Company
		}
		return rep.Hosts[i].Host < rep.Hosts[j].Host
	})
	companies := map[string]bool{}
	for _, s := range rep.SDKs {
		if s.DataCollector && s.Certainty == "found" {
			companies[s.CompanyID] = true
		}
	}
	for _, h := range rep.Hosts {
		if h.Kind == "data_collector" {
			key := h.Company
			if h.CompanyID != nil {
				key = *h.CompanyID
			}
			companies[key] = true
		}
	}
	rep.DataCollectors = len(companies)
	rep.AppleLabel, rep.GoogleDataSafety = labels(rep.SDKs)
	return rep, nil
}

type errString string

func (e errString) Error() string { return string(e) }

const errNotDir = errString("not a folder")

func readSmall(path string, limit int64) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.Size() > limit {
		return nil, errString("too large")
	}
	return os.ReadFile(path)
}

func parserFor(name, rel string) func([]byte) []Package {
	switch name {
	case "package.json":
		return parsePackageJSON
	case "package-lock.json", "npm-shrinkwrap.json":
		return parsePackageLock
	case "yarn.lock":
		return parseYarnLock
	case "pnpm-lock.yaml":
		return parsePnpmLock
	case "Podfile":
		return parsePodfile
	case "Podfile.lock":
		return parsePodfileLock
	case "Package.resolved":
		return parsePackageResolved
	case "Package.swift":
		return parsePackageSwift
	case "build.gradle", "build.gradle.kts":
		return parseGradle
	case "libs.versions.toml":
		return parseVersionCatalog
	case "requirements.txt", "requirements-dev.txt", "requirements.in":
		return parseRequirements
	case "pyproject.toml":
		return parsePyproject
	case "Pipfile":
		return parsePipfile
	case "pubspec.yaml":
		return parsePubspec
	}
	if strings.HasPrefix(name, "requirements") && strings.HasSuffix(name, ".txt") {
		return parseRequirements
	}
	return nil
}

// ---------------------------------------------------------------------------------------------------------------
// Matching

func normalizePackage(eco, name string) string {
	name = strings.TrimSpace(name)
	switch eco {
	case "pypi":
		return strings.ToLower(rePyNorm.ReplaceAllString(name, "-"))
	case "swiftpm":
		return normalizeRepoURL(name)
	case "cocoapods", "gradle", "npm", "pub":
		return strings.ToLower(name)
	}
	return name
}

var rePyNorm = regexp.MustCompile(`[-_.]+`)

func normalizeRepoURL(u string) string {
	u = strings.ToLower(strings.TrimSpace(u))
	for _, p := range []string{"https://", "http://", "ssh://", "git://", "git@"} {
		u = strings.TrimPrefix(u, p)
	}
	u = strings.Replace(u, "github.com:", "github.com/", 1)
	u = strings.TrimPrefix(u, "www.")
	u = strings.TrimSuffix(strings.TrimSuffix(u, "/"), ".git")
	return u
}

func matchSDKs(pkgs []Package, ix *lookup.Index, m *data.SDKMap) []SDKFinding {
	type key struct{ eco, name string }
	sure := map[key][]int{}
	maybe := map[key][]int{}
	for i, s := range m.SDKs {
		for eco, names := range s.Packages {
			for _, n := range names {
				k := key{eco, normalizePackage(eco, n)}
				sure[k] = append(sure[k], i)
			}
		}
		for eco, names := range s.Maybe {
			for _, n := range names {
				k := key{eco, normalizePackage(eco, n)}
				maybe[k] = append(maybe[k], i)
			}
		}
	}
	found := map[int]*SDKFinding{}
	seen := map[string]bool{}
	add := func(i int, p Package, certain bool) {
		f := found[i]
		if f == nil {
			s := m.SDKs[i]
			f = &SDKFinding{SDK: s.ID, Name: s.Name, CompanyID: s.Company, Certainty: "may include", FoundIn: []Found{}}
			if c := ix.Company(s.Company); c != nil {
				sum := ix.Summary(c)
				f.Company, f.Role, f.RoleLabel, f.Risk, f.DataCollector = c.Name, c.Role, sum.RoleLabel, sum.Risk, c.DataCollector
			} else {
				f.Company = s.Company
			}
			if h, ok := m.HintsByRole[f.Role]; ok {
				f.Hints = &StoreHints{AppleTypes: h.Apple.Types, ApplePurposes: h.Apple.Purposes, AppleTracking: h.Apple.Tracking,
					GoogleTypes: h.Google.Types, GooglePurposes: h.Google.Purposes, GoogleShared: h.Google.Shared}
			}
			found[i] = f
		}
		if certain {
			f.Certainty = "found"
		}
		sk := strconv.Itoa(i) + "\x00" + p.File + "\x00" + p.Name
		if !seen[sk] {
			seen[sk] = true
			f.FoundIn = append(f.FoundIn, Found{File: p.File, Package: p.Name, Ecosystem: p.Ecosystem})
		}
	}
	for _, p := range pkgs {
		n := normalizePackage(p.Ecosystem, p.Name)
		cands := []string{n}
		if p.Ecosystem == "cocoapods" { // "Firebase/Analytics" is listed whole; "FBSDKCoreKit/Core" by its pod
			if i := strings.Index(n, "/"); i > 0 {
				cands = append(cands, n[:i])
			}
		}
		for _, c := range cands {
			for _, i := range sure[key{p.Ecosystem, c}] {
				add(i, p, true)
			}
			for _, i := range maybe[key{p.Ecosystem, c}] {
				add(i, p, false)
			}
		}
	}
	out := make([]SDKFinding, 0, len(found))
	for _, f := range found {
		out = append(out, *f)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Certainty != out[j].Certainty {
			return out[i].Certainty == "found"
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func labels(f []SDKFinding) (apple, google LabelSummary) {
	at, ap, gt, gp := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, s := range f {
		if s.Certainty != "found" || s.Hints == nil {
			continue
		}
		for _, x := range s.Hints.AppleTypes {
			at[x] = true
		}
		for _, x := range s.Hints.ApplePurposes {
			ap[x] = true
		}
		for _, x := range s.Hints.GoogleTypes {
			gt[x] = true
		}
		for _, x := range s.Hints.GooglePurposes {
			gp[x] = true
		}
		apple.Flag = apple.Flag || s.Hints.AppleTracking
		google.Flag = google.Flag || s.Hints.GoogleShared
	}
	apple.DataTypes, apple.Purposes, google.DataTypes, google.Purposes = keys(at), keys(ap), keys(gt), keys(gp)
	return
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------------------------------------------------------
// Addresses in source

var reURLHost = regexp.MustCompile(`(?i)(?:https?:|wss?:)?//((?:[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9])`)

func scanSource(path, rel string, ix *lookup.Index, hosts map[string]*HostFinding) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	line := 0
	for sc.Scan() {
		line++
		text := sc.Text()
		if !strings.Contains(text, "//") {
			continue
		}
		for _, m := range reURLHost.FindAllStringSubmatch(text, -1) {
			r := ix.Resolve(m[1])
			if r.Error != "" || (r.Kind != "data_collector" && r.Kind != "scam") {
				continue
			}
			h := hosts[r.Host]
			if h == nil {
				h = &HostFinding{Host: r.Host, CompanyID: r.Company.ID, Company: r.Company.Name, Role: r.Company.Role,
					RoleLabel: r.Company.RoleLabel, Risk: r.Company.Risk, Kind: r.Kind, Where: []string{}}
				hosts[r.Host] = h
			}
			h.Count++
			if len(h.Where) < 5 {
				h.Where = append(h.Where, rel+":"+strconv.Itoa(line))
			}
		}
	}
}
