package config

import (
	"hash/crc32"
	"regexp"
)

const b62 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

var keyPattern = regexp.MustCompile(`^pvz_(?:(live|test)_(sk|pk)|(cli)|(demo)_pk)_([0-9A-Za-z]{30})([0-9A-Za-z]{6})$`)

func base62(n uint32, width int) string {
	s := ""
	for {
		s = string(b62[n%62]) + s
		n /= 62
		if n == 0 {
			break
		}
	}
	for len(s) < width {
		s = "0" + s
	}
	return s
}

// KeyKind says what a key is ("cli", "secret", "publishable", "demo") and whether its checksum is right, so a typo
// is caught before any request.
func KeyKind(key string) (kind, mode string, ok bool) {
	m := keyPattern.FindStringSubmatch(key)
	if m == nil {
		return "", "", false
	}
	if m[4] != "" {
		return "demo", "demo", true
	}
	if base62(crc32.ChecksumIEEE([]byte(m[5])), 6) != m[6] {
		return "", "", false
	}
	if m[3] != "" {
		return "cli", "live", true
	}
	if m[2] == "sk" {
		return "secret", m[1], true
	}
	return "publishable", m[1], true
}

// Mask shows only the start and the last four characters of a key.
func Mask(key string) string {
	if len(key) < 16 {
		return "…"
	}
	head := key[:8]
	if m := keyPattern.FindStringSubmatch(key); m != nil {
		head = key[:len(key)-36]
	}
	return head + "…" + key[len(key)-4:]
}

func checksumFor(body string) string { return base62(crc32.ChecksumIEEE([]byte(body)), 6) }
