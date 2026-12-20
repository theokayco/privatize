// Package lookup holds the string side of the Privatize lookup algorithm (normalizeHost, suffixes, registrable,
// linkCandidates), ported from lists/lib/lookup.mjs. Ports must give the same answers; see offline/offline_test.go.
// MIT License. Copyright 2026 The Okay Company.
package lookup

import (
	"net/url"
	"regexp"
	"strings"
)

var (
	ipv6Literal = regexp.MustCompile(`^\[.*\]`)
	portSuffix  = regexp.MustCompile(`:[0-9]+$`)
	ipv4        = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{1,3}){3}$`)
	hostname    = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]{0,62})(\.[a-z0-9_]([a-z0-9_-]{0,62}))*$`)
	urlScheme   = regexp.MustCompile(`^[a-z][a-z0-9+.-]*:`)
)

// Schemes whose hosts a WHATWG URL parser turns into punycode. Other schemes keep an opaque, percent-encoded host.
var specialSchemes = map[string]bool{"http": true, "https": true, "ws": true, "wss": true, "ftp": true, "file": true}

// NormalizeHost lower-cases, strips a trailing dot, a port, a scheme and a path; ok is false for anything that
// isn't a hostname.
func NormalizeHost(input string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(input))
	if s == "" {
		return "", false
	}
	if strings.Contains(s, "://") {
		h, ok := urlHostname(s)
		if !ok {
			return "", false
		}
		s = h
	} else {
		s = strings.SplitN(s, "/", 2)[0]
		s = strings.SplitN(s, "?", 2)[0]
		s = strings.SplitN(s, "#", 2)[0]
		if i := strings.LastIndex(s, "@"); i >= 0 {
			s = s[i+1:]
		}
		if ipv6Literal.MatchString(s) {
			return "", false
		}
		s = portSuffix.ReplaceAllString(s, "")
	}
	s = strings.TrimSuffix(s, ".")
	s = strings.TrimPrefix(s, "*.")
	if n := utf16Len(s); n < 1 || n > 253 {
		return "", false
	}
	if !isASCII(s) {
		var ok bool
		if s, ok = toASCII(s); !ok {
			return "", false
		}
	}
	if !hostname.MatchString(s) {
		return "", false
	}
	return s, true
}

// urlHostname stands in for JavaScript's new URL(s).hostname.
func urlHostname(s string) (string, bool) {
	if !urlScheme.MatchString(s) {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", false
	}
	h := u.Hostname()
	if strings.Contains(u.Host, "[") {
		return "[" + h + "]", true // IPv6 literal: rejected later, as in JavaScript
	}
	if !isASCII(h) {
		if !specialSchemes[u.Scheme] {
			return "", false // opaque host: percent-encoded in JavaScript, never a valid hostname
		}
		return toASCII(h)
	}
	return h, true
}

// toASCII turns an internationalised name into its punycode form, as a URL parser does.
// Gap: Go's standard library has no Unicode NFC normalisation, so names typed in decomposed form (rare) can differ
// from the JavaScript answer.
func toASCII(s string) (string, bool) {
	s = strings.NewReplacer("。", ".", "．", ".", "｡", ".").Replace(s)
	labels := strings.Split(s, ".")
	for i, l := range labels {
		if !isASCII(l) {
			labels[i] = "xn--" + punycode(l)
		}
	}
	return strings.Join(labels, "."), true
}

// IsIP reports whether host looks like an IPv4 address.
func IsIP(host string) bool { return ipv4.MatchString(host) }

// Suffixes is the host and each parent domain above it, most specific first, never a bare top-level name.
func Suffixes(host string) []string {
	labels := strings.Split(host, ".")
	out := []string{}
	for i := 0; i < len(labels)-1; i++ {
		out = append(out, strings.Join(labels[i:], "."))
	}
	if len(labels) == 1 {
		out = append(out, host)
	}
	return out
}

// Registrable is the part of a host someone registered ("ads.example.co.uk" → "example.co.uk").
func Registrable(host string, sharedEndings map[string]bool) string {
	labels := strings.Split(host, ".")
	n := len(labels) - 1
	if n > 3 {
		n = 3
	}
	for ; n >= 2; n-- {
		if sharedEndings[strings.Join(labels[len(labels)-n:], ".")] {
			return strings.Join(labels[len(labels)-n-1:], ".")
		}
	}
	if len(labels) < 2 {
		return host
	}
	return strings.Join(labels[len(labels)-2:], ".")
}

// LinkCandidates is the names a link check hashes for one link: the host and each parent domain.
func LinkCandidates(link string) []string {
	host, ok := NormalizeHost(link)
	if !ok {
		return []string{}
	}
	return Suffixes(host)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// utf16Len counts like JavaScript's String.length.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}
