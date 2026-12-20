// Host names, the way lists/lib/lookup.mjs reads them (normalizeHost, suffixes, linkCandidates), for private link checks.
// MIT License. Copyright 2026 The Okay Company.
package app.privatize

import java.net.IDN
import java.net.URLDecoder
import java.nio.charset.StandardCharsets
import java.security.MessageDigest

object HostNames {
    private val HOST = Regex("^[a-z0-9_]([a-z0-9_-]{0,62})(\\.[a-z0-9_]([a-z0-9_-]{0,62}))*$")
    private val PORT = Regex(":[0-9]+$")
    private val SCHEME = Regex("^[a-z][a-z0-9+.-]*$")

    /**
     * Lower-cases, strips a trailing dot, a port, a scheme and a path; returns null for anything that isn't a hostname.
     * Internationalised names become their xn-- form (java.net.IDN; a very few rare letters can differ from browsers).
     */
    @JvmStatic
    fun normalize(input: String?): String? {
        if (input == null) return null
        var s = input.trim().lowercase()
        if (s.isEmpty()) return null
        if (s.contains("://")) {
            s = urlHost(s) ?: return null
        } else {
            s = s.split("/")[0].split("?")[0].split("#")[0]
            val at = s.lastIndexOf('@')
            if (at >= 0) s = s.substring(at + 1)
            if (s.startsWith("[") && s.indexOf(']') > 0) return null // IPv6 literal
            s = PORT.replace(s, "")
        }
        s = s.removeSuffix(".")
        if (s.startsWith("*.")) s = s.substring(2)
        if (s.isEmpty() || s.length > 253) return null
        if (s.any { it.code > 0x7f }) s = toAscii(s) ?: return null
        return if (HOST.matches(s)) s else null
    }

    /** The host part of a URL ("scheme://user@host:port/path"), like the URL parser in browsers; null if it has none. */
    private fun urlHost(url: String): String? {
        val i = url.indexOf("://")
        if (!SCHEME.matches(url.substring(0, i))) return null
        var rest = url.substring(i + 3)
        val end = rest.indexOfFirst { it == '/' || it == '?' || it == '#' || it == '\\' }
        if (end >= 0) rest = rest.substring(0, end)
        val at = rest.lastIndexOf('@')
        if (at >= 0) rest = rest.substring(at + 1)
        if (rest.startsWith("[")) return rest // IPv6: kept, and refused by the host check like in lookup.mjs
        rest = PORT.replace(rest, "")
        if (rest.contains('%')) {
            rest = try {
                URLDecoder.decode(rest, StandardCharsets.UTF_8).lowercase()
            } catch (e: IllegalArgumentException) {
                return null
            }
        }
        if (rest.isEmpty()) return null
        return if (rest.any { it.code > 0x7f }) toAscii(rest) else rest
    }

    private fun toAscii(s: String): String? = try {
        IDN.toASCII(s, IDN.ALLOW_UNASSIGNED).lowercase()
    } catch (e: IllegalArgumentException) {
        null
    }

    /** The host and each parent domain above it, most specific first, never a bare top-level name. */
    @JvmStatic
    fun suffixes(host: String): List<String> {
        val labels = host.split(".")
        val out = ArrayList<String>()
        for (i in 0 until labels.size - 1) out.add(labels.subList(i, labels.size).joinToString("."))
        if (labels.size == 1) out.add(host)
        return out
    }

    /** The names a private link check hashes for one link: its host and each parent domain, most specific first. */
    @JvmStatic
    fun linkCandidates(url: String): List<String> = normalize(url)?.let { suffixes(it) } ?: emptyList()

    /** SHA-256 of a string as lower-case hex. */
    @JvmStatic
    fun sha256Hex(text: String): String {
        val digest = MessageDigest.getInstance("SHA-256").digest(text.toByteArray(StandardCharsets.UTF_8))
        val sb = StringBuilder(64)
        for (b in digest) sb.append(((b.toInt() and 0xff) + 0x100).toString(16).substring(1))
        return sb.toString()
    }
}
