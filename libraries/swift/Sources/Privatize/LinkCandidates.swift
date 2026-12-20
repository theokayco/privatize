// The names a private link check hashes: a port of normalizeHost, suffixes and linkCandidates from
// lists/lib/lookup.mjs. Internationalised names are converted with Punycode (RFC 3492) after NFC; the reference uses the
// WHATWG URL parser (UTS #46), which also maps a few rare characters (full-width letters, ß) that this port leaves alone.
// MIT License. Copyright 2026 The Okay Company.
import Foundation

public enum HostNames {
    /// Lower-cases, strips a trailing dot, a port, a scheme and a path; nil for anything that isn't a hostname.
    public static func normalize(_ input: String) -> String? {
        var s = input.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if s.isEmpty { return nil }
        if let schemeEnd = s.range(of: "://") {
            guard let host = hostFromURL(s, schemeEnd: schemeEnd) else { return nil }
            s = host
        } else {
            s = String(s.split(separator: "/", omittingEmptySubsequences: false).first ?? "")
            s = String(s.split(separator: "?", omittingEmptySubsequences: false).first ?? "")
            s = String(s.split(separator: "#", omittingEmptySubsequences: false).first ?? "")
            if let at = s.lastIndex(of: "@") { s = String(s[s.index(after: at)...]) }
            if s.hasPrefix("["), s.dropFirst().contains("]") { return nil } // IPv6 literal
            s = stripPort(s)
        }
        if s.hasSuffix(".") { s.removeLast() }
        if s.hasPrefix("*.") { s.removeFirst(2) }
        if s.isEmpty || s.count > 253 { return nil }
        if s.unicodeScalars.contains(where: { $0.value > 0x7f }) {
            guard let ascii = toASCII(s) else { return nil }
            s = ascii
        }
        return isValidHostname(s) ? s : nil
    }

    /// The host and each parent domain above it, most specific first, never a bare top-level name.
    public static func suffixes(_ host: String) -> [String] {
        let labels = host.split(separator: ".", omittingEmptySubsequences: false).map(String.init)
        if labels.count == 1 { return [host] }
        return (0..<(labels.count - 1)).map { labels[$0...].joined(separator: ".") }
    }

    /// The names a link check hashes for one link: the host and each parent domain, most specific first.
    public static func linkCandidates(_ url: String) -> [String] {
        guard let host = normalize(url) else { return [] }
        return suffixes(host)
    }

    // MARK: - Helpers

    private static func hostFromURL(_ s: String, schemeEnd: Range<String.Index>) -> String? {
        let scheme = s[..<schemeEnd.lowerBound]
        guard let first = scheme.unicodeScalars.first, isASCIILetter(first),
              scheme.unicodeScalars.allSatisfy({ isASCIILetter($0) || isASCIIDigit($0) || "+.-".unicodeScalars.contains($0) })
        else { return nil }
        let rest = s[schemeEnd.upperBound...]
        var authority = String(rest.prefix(while: { !"/?#\\".contains($0) }))
        if let at = authority.lastIndex(of: "@") { authority = String(authority[authority.index(after: at)...]) }
        if authority.hasPrefix("[") { return nil } // IPv6 literal: never a hostname here
        if let colon = authority.lastIndex(of: ":") {
            let port = authority[authority.index(after: colon)...]
            guard port.unicodeScalars.allSatisfy(isASCIIDigit) else { return nil }
            authority = String(authority[..<colon])
        }
        return authority.isEmpty ? nil : authority
    }

    private static func stripPort(_ s: String) -> String {
        guard let colon = s.lastIndex(of: ":") else { return s }
        let port = s[s.index(after: colon)...]
        guard !port.isEmpty, port.unicodeScalars.allSatisfy(isASCIIDigit) else { return s }
        return String(s[..<colon])
    }

    /// ^[a-z0-9_]([a-z0-9_-]{0,62})(\.[a-z0-9_]([a-z0-9_-]{0,62}))*$
    static func isValidHostname(_ s: String) -> Bool {
        let labels = s.split(separator: ".", omittingEmptySubsequences: false)
        for label in labels {
            let u = Array(label.unicodeScalars)
            guard !u.isEmpty, u.count <= 63 else { return false }
            guard isLower(u[0]) || isASCIIDigit(u[0]) || u[0] == "_" else { return false }
            for c in u.dropFirst() where !(isLower(c) || isASCIIDigit(c) || c == "_" || c == "-") { return false }
        }
        return true
    }

    private static func toASCII(_ s: String) -> String? {
        let mapped = s.precomposedStringWithCanonicalMapping.lowercased()
            .replacingOccurrences(of: "\u{3002}", with: ".").replacingOccurrences(of: "\u{FF0E}", with: ".")
            .replacingOccurrences(of: "\u{FF61}", with: ".")
        var out: [String] = []
        for label in mapped.split(separator: ".", omittingEmptySubsequences: false) {
            if label.unicodeScalars.allSatisfy({ $0.value < 0x80 }) { out.append(String(label)); continue }
            guard let encoded = Punycode.encode(String(label)) else { return nil }
            out.append("xn--" + encoded)
        }
        return out.joined(separator: ".")
    }

    private static func isASCIILetter(_ c: Unicode.Scalar) -> Bool { (c >= "a" && c <= "z") || (c >= "A" && c <= "Z") }
    private static func isLower(_ c: Unicode.Scalar) -> Bool { c >= "a" && c <= "z" }
    private static func isASCIIDigit(_ c: Unicode.Scalar) -> Bool { c >= "0" && c <= "9" }
}

/// Punycode (RFC 3492) encoding of one label.
enum Punycode {
    static func encode(_ input: String) -> String? {
        let base = 36, tMin = 1, tMax = 26, skew = 38, damp = 700
        let scalars = input.unicodeScalars.map { Int($0.value) }
        var output = scalars.filter { $0 < 0x80 }.map { Character(Unicode.Scalar(UInt8($0))) }
        let basicCount = output.count
        var handled = basicCount
        if basicCount > 0 { output.append("-") }
        var n = 0x80, delta = 0, bias = 72

        func digit(_ d: Int) -> Character { Character(Unicode.Scalar(UInt8(d < 26 ? d + 97 : d + 22))) }
        func adapt(_ delta: Int, _ numPoints: Int, _ first: Bool) -> Int {
            var delta = first ? delta / damp : delta / 2
            delta += delta / numPoints
            var k = 0
            while delta > ((base - tMin) * tMax) / 2 { delta /= base - tMin; k += base }
            return k + (base - tMin + 1) * delta / (delta + skew)
        }

        while handled < scalars.count {
            guard let m = scalars.filter({ $0 >= n }).min() else { return nil }
            guard (m - n) <= (Int.max - delta) / (handled + 1) else { return nil }
            delta += (m - n) * (handled + 1)
            n = m
            for c in scalars {
                if c < n { delta += 1 }
                if c == n {
                    var q = delta, k = base
                    while true {
                        let t = k <= bias ? tMin : (k >= bias + tMax ? tMax : k - bias)
                        if q < t { break }
                        output.append(digit(t + (q - t) % (base - t)))
                        q = (q - t) / (base - t)
                        k += base
                    }
                    output.append(digit(q))
                    bias = adapt(delta, handled + 1, handled == basicCount)
                    delta = 0
                    handled += 1
                }
            }
            delta += 1
            n += 1
        }
        return String(output)
    }
}
