package audit

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Each parser reads one kind of dependency file and returns the packages it names. They are forgiving: a file that
// doesn't parse gives what could be read, never an error.

func lines(b []byte) []string {
	return strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
}

func indent(l string) int { return len(l) - len(strings.TrimLeft(l, " \t")) }

// ---------------------------------------------------------------------------------------------------------------
// npm

func parsePackageJSON(b []byte) []Package {
	var p map[string]json.RawMessage
	if json.Unmarshal(b, &p) != nil {
		return nil
	}
	var out []Package
	for _, k := range []string{"dependencies", "devDependencies", "peerDependencies", "optionalDependencies"} {
		var deps map[string]any
		if json.Unmarshal(p[k], &deps) == nil {
			for name := range deps {
				out = append(out, Package{Ecosystem: "npm", Name: name})
			}
		}
	}
	return out
}

func parsePackageLock(b []byte) []Package {
	var lock struct {
		Packages     map[string]json.RawMessage `json:"packages"`
		Dependencies map[string]json.RawMessage `json:"dependencies"`
	}
	if json.Unmarshal(b, &lock) != nil {
		return nil
	}
	var out []Package
	for path := range lock.Packages {
		i := strings.LastIndex(path, "node_modules/")
		if i < 0 {
			continue
		}
		out = append(out, Package{Ecosystem: "npm", Name: path[i+len("node_modules/"):]})
	}
	var walk func(map[string]json.RawMessage)
	walk = func(deps map[string]json.RawMessage) {
		for name, raw := range deps {
			out = append(out, Package{Ecosystem: "npm", Name: name})
			var d struct {
				Dependencies map[string]json.RawMessage `json:"dependencies"`
			}
			if json.Unmarshal(raw, &d) == nil && d.Dependencies != nil {
				walk(d.Dependencies)
			}
		}
	}
	walk(lock.Dependencies)
	return out
}

// npmName takes the package name out of a "name@range" spec ("@scope/pkg@^1", "pkg@npm:^2").
func npmName(spec string) string {
	spec = strings.Trim(strings.TrimSpace(spec), `"'`)
	at := strings.LastIndex(spec, "@")
	if at <= 0 {
		return spec
	}
	name := spec[:at]
	if i := strings.Index(name, "@npm:"); i > 0 { // "alias@npm:real@1" keeps the alias's spec; take the real name
		name = name[:i]
	}
	return name
}

func parseYarnLock(b []byte) []Package {
	var out []Package
	for _, l := range lines(b) {
		if l == "" || l[0] == ' ' || l[0] == '#' || !strings.HasSuffix(l, ":") {
			continue
		}
		for _, spec := range strings.Split(strings.TrimSuffix(l, ":"), ",") {
			spec = strings.Trim(strings.TrimSpace(spec), `"`)
			if spec == "__metadata" || spec == "" {
				continue
			}
			// Yarn 2+: "pkg@npm:^1.0.0"
			if i := strings.Index(spec, "@npm:"); i > 0 {
				spec = spec[:i] + "@x"
			}
			if n := npmName(spec); n != "" {
				out = append(out, Package{Ecosystem: "npm", Name: n})
			}
		}
	}
	return out
}

var (
	rePnpmV6  = regexp.MustCompile(`^\s+['"]?/?(@[^/\s'"@]+/[^\s'"@/(]+|[^@/\s'"(][^\s'"@/(]*)@\d`)
	rePnpmV5  = regexp.MustCompile(`^\s+/(@[^/\s]+/[^/\s]+|[^@/\s][^/\s]*)/\d`)
	rePnpmDep = regexp.MustCompile(`^\s+['"]?(@?[A-Za-z0-9][^\s'":]*)['"]?:(\s|$)`)
)

func parsePnpmLock(b []byte) []Package {
	var out []Package
	depIndent := -1
	for _, l := range lines(b) {
		if strings.TrimSpace(l) == "" {
			continue
		}
		ind := indent(l)
		t := strings.TrimSpace(l)
		if depIndent >= 0 && ind <= depIndent {
			depIndent = -1
		}
		switch t {
		case "dependencies:", "devDependencies:", "optionalDependencies:", "peerDependencies:":
			depIndent = ind
			continue
		}
		if m := rePnpmV6.FindStringSubmatch(l); m != nil {
			out = append(out, Package{Ecosystem: "npm", Name: m[1]})
			continue
		}
		if m := rePnpmV5.FindStringSubmatch(l); m != nil {
			out = append(out, Package{Ecosystem: "npm", Name: m[1]})
			continue
		}
		if depIndent >= 0 && ind > depIndent {
			if m := rePnpmDep.FindStringSubmatch(l); m != nil && !strings.Contains(t, "specifier") && m[1] != "version" {
				out = append(out, Package{Ecosystem: "npm", Name: m[1]})
			}
		}
	}
	return out
}

// ---------------------------------------------------------------------------------------------------------------
// CocoaPods and Swift Package Manager

var (
	rePod      = regexp.MustCompile(`^\s*pod\s+['"]([^'"]+)['"]`)
	rePodLock  = regexp.MustCompile(`^\s*-\s+"?([^\s"(:]+)`)
	reSwiftPkg = regexp.MustCompile(`\.package\s*\(\s*(?:name:\s*"[^"]*"\s*,\s*)?url:\s*"([^"]+)"`)
)

func parsePodfile(b []byte) []Package {
	var out []Package
	for _, l := range lines(b) {
		if m := rePod.FindStringSubmatch(l); m != nil {
			out = append(out, Package{Ecosystem: "cocoapods", Name: m[1]})
		}
	}
	return out
}

func parsePodfileLock(b []byte) []Package {
	var out []Package
	in := false
	for _, l := range lines(b) {
		if !strings.HasPrefix(l, " ") && strings.HasSuffix(strings.TrimSpace(l), ":") {
			in = strings.TrimSpace(l) == "PODS:" || strings.TrimSpace(l) == "DEPENDENCIES:"
			continue
		}
		if in {
			if m := rePodLock.FindStringSubmatch(l); m != nil {
				out = append(out, Package{Ecosystem: "cocoapods", Name: m[1]})
			}
		}
	}
	return out
}

func parsePackageResolved(b []byte) []Package {
	var r struct {
		Object struct {
			Pins []struct {
				RepositoryURL string `json:"repositoryURL"`
			} `json:"pins"`
		} `json:"object"`
		Pins []struct {
			Location string `json:"location"`
		} `json:"pins"`
	}
	if json.Unmarshal(b, &r) != nil {
		return nil
	}
	var out []Package
	for _, p := range r.Object.Pins { // version 1
		out = append(out, Package{Ecosystem: "swiftpm", Name: p.RepositoryURL})
	}
	for _, p := range r.Pins { // versions 2 and 3
		out = append(out, Package{Ecosystem: "swiftpm", Name: p.Location})
	}
	return out
}

func parsePackageSwift(b []byte) []Package {
	var out []Package
	for _, m := range reSwiftPkg.FindAllStringSubmatch(string(b), -1) {
		out = append(out, Package{Ecosystem: "swiftpm", Name: m[1]})
	}
	return out
}

// ---------------------------------------------------------------------------------------------------------------
// Gradle

var (
	reGradleCoord = regexp.MustCompile(`["']([A-Za-z0-9_.\-]+):([A-Za-z0-9_.\-]+)(?::[^"'\s]*)?["']`)
	reGradleMap   = regexp.MustCompile(`group\s*[:=]\s*["']([^"']+)["']\s*,\s*name\s*[:=]\s*["']([^"']+)["']`)
	reTomlModule  = regexp.MustCompile(`module\s*=\s*["']([^"':]+):([^"':]+)["']`)
	reTomlGroup   = regexp.MustCompile(`group\s*=\s*["']([^"']+)["']\s*,\s*name\s*=\s*["']([^"']+)["']`)
	reTomlString  = regexp.MustCompile(`^\s*[A-Za-z0-9_.\-]+\s*=\s*["']([^"':]+):([^"':]+):[^"']*["']`)
)

func parseGradle(b []byte) []Package {
	var out []Package
	for _, l := range lines(b) {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "//") {
			continue
		}
		for _, m := range reGradleCoord.FindAllStringSubmatch(l, -1) {
			if strings.Contains(m[1], ".") { // a group id; skips "key:value" strings that aren't coordinates
				out = append(out, Package{Ecosystem: "gradle", Name: m[1] + ":" + m[2]})
			}
		}
		for _, m := range reGradleMap.FindAllStringSubmatch(l, -1) {
			out = append(out, Package{Ecosystem: "gradle", Name: m[1] + ":" + m[2]})
		}
	}
	return out
}

func parseVersionCatalog(b []byte) []Package {
	var out []Package
	section := ""
	for _, l := range lines(b) {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			section = t
			continue
		}
		if section != "[libraries]" && section != "[plugins]" {
			continue
		}
		for _, re := range []*regexp.Regexp{reTomlModule, reTomlGroup, reTomlString} {
			if m := re.FindStringSubmatch(l); m != nil {
				out = append(out, Package{Ecosystem: "gradle", Name: m[1] + ":" + m[2]})
				break
			}
		}
	}
	return out
}

// ---------------------------------------------------------------------------------------------------------------
// Python

var rePyReq = regexp.MustCompile(`^\s*([A-Za-z0-9][A-Za-z0-9._\-]*)`)

func pyName(req string) string {
	req = strings.TrimSpace(req)
	if req == "" || strings.HasPrefix(req, "#") || strings.HasPrefix(req, "-") {
		return ""
	}
	if m := rePyReq.FindStringSubmatch(req); m != nil {
		return m[1]
	}
	return ""
}

func parseRequirements(b []byte) []Package {
	var out []Package
	for _, l := range lines(b) {
		if n := pyName(l); n != "" {
			out = append(out, Package{Ecosystem: "pypi", Name: n})
		}
	}
	return out
}

var reQuoted = regexp.MustCompile(`"([^"]*)"|'([^']*)'`)
var reTomlKey = regexp.MustCompile(`^\s*["']?([A-Za-z0-9][A-Za-z0-9._\-]*)["']?\s*=`)

func parsePyproject(b []byte) []Package {
	var out []Package
	section := ""
	inArray := false
	addQuoted := func(l string) {
		for _, m := range reQuoted.FindAllStringSubmatch(l, -1) {
			q := m[1] + m[2]
			if n := pyName(q); n != "" {
				out = append(out, Package{Ecosystem: "pypi", Name: n})
			}
		}
	}
	for _, l := range lines(b) {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "#") {
			continue
		}
		if inArray {
			addQuoted(cutComment(t))
			if strings.Contains(t, "]") {
				inArray = false
			}
			continue
		}
		if strings.HasPrefix(t, "[") && !strings.Contains(t, "=") {
			section = t
			continue
		}
		poetry := strings.HasPrefix(section, "[tool.poetry.") && strings.HasSuffix(section, "dependencies]")
		if poetry {
			if m := reTomlKey.FindStringSubmatch(t); m != nil && m[1] != "python" {
				out = append(out, Package{Ecosystem: "pypi", Name: m[1]})
			}
			continue
		}
		arraySection := section == "[project.optional-dependencies]" || section == "[dependency-groups]"
		if (section == "[project]" && strings.HasPrefix(t, "dependencies")) || (arraySection && strings.Contains(t, "=")) {
			if i := strings.Index(t, "["); i >= 0 {
				rest := t[i:]
				addQuoted(cutComment(rest))
				if !strings.Contains(rest, "]") {
					inArray = true
				}
			}
		}
	}
	return out
}

func cutComment(s string) string {
	if i := strings.Index(s, " #"); i >= 0 {
		return s[:i]
	}
	return s
}

func parsePipfile(b []byte) []Package {
	var out []Package
	section := ""
	for _, l := range lines(b) {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			section = t
			continue
		}
		if section == "[packages]" || section == "[dev-packages]" {
			if m := reTomlKey.FindStringSubmatch(t); m != nil {
				out = append(out, Package{Ecosystem: "pypi", Name: m[1]})
			}
		}
	}
	return out
}

// ---------------------------------------------------------------------------------------------------------------
// Flutter

var reYamlKey = regexp.MustCompile(`^(\s+)([A-Za-z0-9_]+)\s*:`)

func parsePubspec(b []byte) []Package {
	var out []Package
	in := false
	childIndent := -1
	for _, l := range lines(b) {
		if strings.TrimSpace(l) == "" || strings.HasPrefix(strings.TrimSpace(l), "#") {
			continue
		}
		if indent(l) == 0 {
			k := strings.TrimSpace(l)
			in = k == "dependencies:" || k == "dev_dependencies:" || k == "dependency_overrides:"
			childIndent = -1
			continue
		}
		if !in {
			continue
		}
		if m := reYamlKey.FindStringSubmatch(l); m != nil {
			if childIndent < 0 {
				childIndent = len(m[1])
			}
			if len(m[1]) == childIndent {
				out = append(out, Package{Ecosystem: "pub", Name: m[2]})
			}
		}
	}
	return out
}
