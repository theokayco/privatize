// Package filter is the lookup filter behind `privatize block` on a Mac and on Linux: a small DNS server on this
// computer that the system sends its address lookups to. It answers data-collector and scam addresses itself
// (0.0.0.0, so nothing goes out) and passes everything else on to the network's own DNS server, unchanged.
// Like the Privatize app, it matches whole domains, so one entry covers every address under it, and its lists can
// be any size without slowing lookups down.
package filter

import (
	"encoding/binary"
	"errors"
	"strings"
)

// DNS record types the filter cares about.
const (
	typeA     = 1
	typeCNAME = 5
	typeTXT   = 16
	typeAAAA  = 28
	typeOPT   = 41

	rcodeNoError  = 0
	rcodeServFail = 2
	rcodeNXDomain = 3
)

var errShort = errors.New("dns: message too short")

// question is the one question of a query.
type question struct {
	name  string // lower case, without the final dot
	qtype uint16
	end   int // offset just past the question in the message
}

var typeNames = map[uint16]string{1: "A", 2: "NS", 5: "CNAME", 6: "SOA", 12: "PTR", 15: "MX", 16: "TXT", 28: "AAAA",
	33: "SRV", 64: "SVCB", 65: "HTTPS", 255: "ANY"}

func typeName(t uint16) string {
	if s, ok := typeNames[t]; ok {
		return s
	}
	return "TYPE" + itoa(int(t))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 && i > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// parseQuery reads a query's header and its single question. ok is false for anything else (not a query, no
// question, or several), which the filter passes on untouched.
func parseQuery(msg []byte) (q question, ok bool) {
	if len(msg) < 12 {
		return q, false
	}
	flags := binary.BigEndian.Uint16(msg[2:])
	if flags&0x8000 != 0 || (flags>>11)&0xf != 0 { // a response, or not a standard query
		return q, false
	}
	if binary.BigEndian.Uint16(msg[4:]) != 1 {
		return q, false
	}
	name, off, err := readName(msg, 12)
	if err != nil || off+4 > len(msg) {
		return q, false
	}
	return question{name: name, qtype: binary.BigEndian.Uint16(msg[off:]), end: off + 4}, true
}

// readName reads a possibly compressed name at off and returns it with the offset after it.
func readName(msg []byte, off int) (string, int, error) {
	var labels []string
	end := -1
	for jumps := 0; ; {
		if off >= len(msg) {
			return "", 0, errShort
		}
		l := int(msg[off])
		switch {
		case l == 0:
			if end < 0 {
				end = off + 1
			}
			return strings.ToLower(strings.Join(labels, ".")), end, nil
		case l&0xc0 == 0xc0:
			if off+1 >= len(msg) {
				return "", 0, errShort
			}
			if end < 0 {
				end = off + 2
			}
			if jumps++; jumps > 32 {
				return "", 0, errors.New("dns: compression loop")
			}
			off = int(binary.BigEndian.Uint16(msg[off:]) & 0x3fff)
		case l&0xc0 != 0:
			return "", 0, errors.New("dns: bad label")
		default:
			if off+1+l > len(msg) {
				return "", 0, errShort
			}
			labels = append(labels, string(msg[off+1:off+1+l]))
			off += 1 + l
		}
		if len(labels) > 127 {
			return "", 0, errors.New("dns: name too long")
		}
	}
}

// reply starts an answer to the query: its ID, its question, and the given code, with no records yet.
func reply(query []byte, q question, rcode int) []byte {
	out := make([]byte, 0, q.end+32)
	out = append(out, query[:q.end]...)
	flags := binary.BigEndian.Uint16(query[2:])
	// QR, the query's opcode and RD, RA, and the code. AD, CD and the rest are cleared.
	flags = 0x8000 | (flags & 0x7900) | 0x0080 | uint16(rcode&0xf)
	binary.BigEndian.PutUint16(out[2:], flags)
	binary.BigEndian.PutUint16(out[4:], 1)
	binary.BigEndian.PutUint16(out[6:], 0)
	binary.BigEndian.PutUint16(out[8:], 0)
	binary.BigEndian.PutUint16(out[10:], 0)
	return out
}

// withOPT finishes an answer the filter makes itself: when the query carried an EDNS OPT record, the answer
// carries one back (RFC 6891), as resolvers such as systemd-resolved stop using EDNS with a server that leaves it
// out. The DO bit is kept; the size offered is 1232 bytes.
func withOPT(query []byte, q question, out []byte) []byte {
	if len(query) < 12 || binary.BigEndian.Uint16(query[6:]) != 0 || binary.BigEndian.Uint16(query[8:]) != 0 ||
		binary.BigEndian.Uint16(query[10:]) == 0 {
		return out
	}
	o := q.end
	if o+11 > len(query) || query[o] != 0 || binary.BigEndian.Uint16(query[o+1:]) != typeOPT {
		return out
	}
	do := binary.BigEndian.Uint16(query[o+7:]) & 0x8000
	out = append(out, 0)                              // the root name
	out = binary.BigEndian.AppendUint16(out, typeOPT) // OPT
	out = binary.BigEndian.AppendUint16(out, 1232)    // the size this side takes
	out = append(out, 0, 0)                           // extended code and version
	out = binary.BigEndian.AppendUint16(out, do)
	out = binary.BigEndian.AppendUint16(out, 0) // no options
	binary.BigEndian.PutUint16(out[10:], 1)
	return out
}

// addRecord appends one answer for the question's name (a pointer to it at offset 12).
func addRecord(msg []byte, rtype uint16, ttl uint32, rdata []byte) []byte {
	msg = append(msg, 0xc0, 12)
	msg = binary.BigEndian.AppendUint16(msg, rtype)
	msg = binary.BigEndian.AppendUint16(msg, 1) // IN
	msg = binary.BigEndian.AppendUint32(msg, ttl)
	msg = binary.BigEndian.AppendUint16(msg, uint16(len(rdata)))
	msg = append(msg, rdata...)
	binary.BigEndian.PutUint16(msg[6:], binary.BigEndian.Uint16(msg[6:])+1)
	return msg
}

// blockedTTL is how long the system may remember a blocked answer.
const blockedTTL = 60

// blockedReply answers a blocked name: 0.0.0.0 for IPv4, :: for IPv6, and no records for any other type (so a
// browser's HTTPS record question gets nothing to go on either).
func blockedReply(query []byte, q question) []byte {
	out := reply(query, q, rcodeNoError)
	switch q.qtype {
	case typeA:
		out = addRecord(out, typeA, blockedTTL, make([]byte, 4))
	case typeAAAA:
		out = addRecord(out, typeAAAA, blockedTTL, make([]byte, 16))
	}
	return out
}

// txtReply answers with one TXT record.
func txtReply(query []byte, q question, text string) []byte {
	if len(text) > 255 {
		text = text[:255]
	}
	return addRecord(reply(query, q, rcodeNoError), typeTXT, 0, append([]byte{byte(len(text))}, text...))
}

// cnames reads where an answer points: the targets of its CNAME records, in order.
func cnames(msg []byte) []string {
	if len(msg) < 12 {
		return nil
	}
	qd := int(binary.BigEndian.Uint16(msg[4:]))
	an := int(binary.BigEndian.Uint16(msg[6:]))
	off := 12
	for i := 0; i < qd; i++ {
		_, next, err := readName(msg, off)
		if err != nil || next+4 > len(msg) {
			return nil
		}
		off = next + 4
	}
	var out []string
	for i := 0; i < an && i < 64; i++ {
		_, next, err := readName(msg, off)
		if err != nil || next+10 > len(msg) {
			return out
		}
		rtype := binary.BigEndian.Uint16(msg[next:])
		rdlen := int(binary.BigEndian.Uint16(msg[next+8:]))
		rdata := next + 10
		if rdata+rdlen > len(msg) {
			return out
		}
		if rtype == typeCNAME {
			if target, _, err := readName(msg, rdata); err == nil && target != "" {
				out = append(out, target)
			}
		}
		off = rdata + rdlen
	}
	return out
}

// truncated says whether a UDP answer was cut short (TC), so it has to be asked again over TCP.
func truncated(msg []byte) bool { return len(msg) >= 4 && msg[2]&0x02 != 0 }

// sameID says whether an answer belongs to the query.
func sameID(query, answer []byte) bool {
	return len(query) >= 2 && len(answer) >= 12 && query[0] == answer[0] && query[1] == answer[1] && answer[2]&0x80 != 0
}

// questionEnd is the offset just past a message's single question.
func questionEnd(msg []byte) (int, bool) {
	if len(msg) < 12 || binary.BigEndian.Uint16(msg[4:]) != 1 {
		return 0, false
	}
	_, off, err := readName(msg, 12)
	if err != nil || off+4 > len(msg) {
		return 0, false
	}
	return off + 4, true
}
