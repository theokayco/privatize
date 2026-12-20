package lookup

import (
	"errors"
	"math"
	"strings"
)

// Punycode (RFC 3492) encoding, written here so the CLI needs nothing outside the Go standard library.
// It covers what the lookup needs: turning an internationalised hostname into its ASCII "xn--" form.

const (
	pcBase        = 36
	pcTMin        = 1
	pcTMax        = 26
	pcSkew        = 38
	pcDamp        = 700
	pcInitialBias = 72
	pcInitialN    = 128
)

var errPunycodeOverflow = errors.New("punycode: overflow")

func pcAdapt(delta, numPoints int, first bool) int {
	if first {
		delta /= pcDamp
	} else {
		delta /= 2
	}
	delta += delta / numPoints
	k := 0
	for delta > ((pcBase-pcTMin)*pcTMax)/2 {
		delta /= pcBase - pcTMin
		k += pcBase
	}
	return k + (pcBase-pcTMin+1)*delta/(delta+pcSkew)
}

func pcDigit(d int) byte {
	if d < 26 {
		return byte('a' + d)
	}
	return byte('0' + d - 26)
}

// punycodeEncode encodes one label (without the "xn--" prefix).
func punycodeEncode(label string) (string, error) {
	runes := []rune(label)
	out := make([]byte, 0, len(label)+8)
	for _, r := range runes {
		if r < 0x80 {
			out = append(out, byte(r))
		}
	}
	b := len(out)
	h := b
	if b > 0 {
		out = append(out, '-')
	}
	n, delta, bias := pcInitialN, 0, pcInitialBias
	for h < len(runes) {
		m := math.MaxInt32
		for _, r := range runes {
			if int(r) >= n && int(r) < m {
				m = int(r)
			}
		}
		if (m - n) > (math.MaxInt32-delta)/(h+1) {
			return "", errPunycodeOverflow
		}
		delta += (m - n) * (h + 1)
		n = m
		for _, r := range runes {
			if int(r) < n {
				delta++
				if delta == math.MaxInt32 {
					return "", errPunycodeOverflow
				}
			}
			if int(r) == n {
				q := delta
				for k := pcBase; ; k += pcBase {
					t := k - bias
					if t < pcTMin {
						t = pcTMin
					} else if t > pcTMax {
						t = pcTMax
					}
					if q < t {
						break
					}
					out = append(out, pcDigit(t+(q-t)%(pcBase-t)))
					q = (q - t) / (pcBase - t)
				}
				out = append(out, pcDigit(q))
				bias = pcAdapt(delta, h+1, h == b)
				delta = 0
				h++
			}
		}
		delta++
		n++
	}
	return string(out), nil
}

// toASCII turns an internationalised hostname into its ASCII form, label by label, the way a URL parser would for
// common names. Dots that look like dots in other scripts count as dots. It returns false for characters a hostname
// can never hold.
func toASCII(host string) (string, bool) {
	host = strings.NewReplacer("。", ".", "．", ".", "｡", ".").Replace(host)
	labels := strings.Split(host, ".")
	for i, l := range labels {
		ascii := true
		for _, r := range l {
			if r >= 0x80 {
				ascii = false
			}
			if r < 0x80 && strings.ContainsRune(forbiddenHostChars, r) {
				return "", false
			}
			if r == 0xfffd || (r >= 0x80 && r <= 0x9f) {
				return "", false
			}
		}
		if ascii {
			continue
		}
		enc, err := punycodeEncode(l)
		if err != nil {
			return "", false
		}
		labels[i] = "xn--" + enc
	}
	return strings.Join(labels, "."), true
}

// Code points the WHATWG URL standard never allows in a host.
const forbiddenHostChars = "\x00\t\n\r #/:<>?@[\\]^|%"
