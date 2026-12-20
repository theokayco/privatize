// A small, strict JSON parser and writer, so the library needs nothing beyond the JDK and the Kotlin stdlib.
// MIT License. Copyright 2026 The Okay Company.
package app.privatize

/** Thrown when text isn't valid JSON. The message says where. */
class JsonException(message: String) : RuntimeException(message)

/**
 * Parses JSON into plain Kotlin values: objects become `Map<String, Any?>` (insertion order kept), arrays `List<Any?>`,
 * strings `String`, whole numbers `Long` (or `Double` when too large), other numbers `Double`, `true`/`false` and `null`.
 */
object Json {
    fun parse(text: String): Any? {
        val p = JsonParser(text)
        p.skipWhitespace()
        val value = p.readValue()
        p.skipWhitespace()
        if (p.pos != text.length) throw p.fail("Unexpected text after the JSON value")
        return value
    }

    /** Writes maps, lists, arrays, strings, numbers, booleans and null as compact JSON. */
    fun write(value: Any?): String {
        val sb = StringBuilder()
        writeTo(sb, value)
        return sb.toString()
    }

    private fun writeTo(sb: StringBuilder, value: Any?) {
        when (value) {
            null -> sb.append("null")
            is String -> writeString(sb, value)
            is Boolean -> sb.append(if (value) "true" else "false")
            is Int, is Long, is Short, is Byte -> sb.append(value.toString())
            is Double -> writeDouble(sb, value)
            is Float -> writeDouble(sb, value.toDouble())
            is Number -> sb.append(value.toString())
            is Map<*, *> -> {
                sb.append('{')
                var first = true
                for ((k, v) in value) {
                    if (!first) sb.append(',')
                    first = false
                    writeString(sb, k.toString())
                    sb.append(':')
                    writeTo(sb, v)
                }
                sb.append('}')
            }
            is Iterable<*> -> {
                sb.append('[')
                var first = true
                for (v in value) {
                    if (!first) sb.append(',')
                    first = false
                    writeTo(sb, v)
                }
                sb.append(']')
            }
            is Array<*> -> writeTo(sb, value.asList())
            else -> throw IllegalArgumentException("Can't write a ${value.javaClass.name} as JSON")
        }
    }

    private fun writeDouble(sb: StringBuilder, d: Double) {
        require(!d.isNaN() && !d.isInfinite()) { "JSON has no NaN or Infinity" }
        if (d == Math.rint(d) && Math.abs(d) < 1e15) sb.append(d.toLong()) else sb.append(d)
    }

    private fun writeString(sb: StringBuilder, s: String) {
        sb.append('"')
        for (c in s) {
            when (c) {
                '"' -> sb.append("\\\"")
                '\\' -> sb.append("\\\\")
                '\n' -> sb.append("\\n")
                '\r' -> sb.append("\\r")
                '\t' -> sb.append("\\t")
                '\b' -> sb.append("\\b")
                '\u000C' -> sb.append("\\f")
                else -> if (c < ' ' || c == ' ' || c == ' ') {
                    sb.append("\\u").append(Integer.toHexString(c.code).padStart(4, '0'))
                } else {
                    sb.append(c)
                }
            }
        }
        sb.append('"')
    }
}

private class JsonParser(private val s: String) {
    var pos = 0

    fun fail(message: String) = JsonException("$message at position $pos")

    private fun peek(): Char = if (pos < s.length) s[pos] else END

    fun skipWhitespace() {
        while (pos < s.length) {
            val c = s[pos]
            if (c == ' ' || c == '\n' || c == '\r' || c == '\t') pos++ else break
        }
    }

    fun readValue(): Any? {
        if (pos >= s.length) throw fail("Unexpected end of JSON")
        val c = s[pos]
        return when {
            c == '{' -> readObject()
            c == '[' -> readArray()
            c == '"' -> readString()
            c == 't' -> literal("true", true)
            c == 'f' -> literal("false", false)
            c == 'n' -> literal("null", null)
            c == '-' || c in '0'..'9' -> readNumber()
            else -> throw fail("Unexpected character '$c'")
        }
    }

    private fun literal(word: String, value: Any?): Any? {
        if (!s.startsWith(word, pos)) throw fail("Expected $word")
        pos += word.length
        return value
    }

    private fun readObject(): Map<String, Any?> {
        pos++ // {
        val out = LinkedHashMap<String, Any?>()
        skipWhitespace()
        if (peek() == '}') {
            pos++
            return out
        }
        while (true) {
            skipWhitespace()
            if (peek() != '"') throw fail("Expected a string key")
            val key = readString()
            skipWhitespace()
            if (peek() != ':') throw fail("Expected ':'")
            pos++
            skipWhitespace()
            out[key] = readValue()
            skipWhitespace()
            when (peek()) {
                ',' -> pos++
                '}' -> {
                    pos++
                    return out
                }
                else -> throw fail("Expected ',' or '}'")
            }
        }
    }

    private fun readArray(): List<Any?> {
        pos++ // [
        val out = ArrayList<Any?>()
        skipWhitespace()
        if (peek() == ']') {
            pos++
            return out
        }
        while (true) {
            skipWhitespace()
            out.add(readValue())
            skipWhitespace()
            when (peek()) {
                ',' -> pos++
                ']' -> {
                    pos++
                    return out
                }
                else -> throw fail("Expected ',' or ']'")
            }
        }
    }

    private fun readString(): String {
        pos++ // opening quote
        val sb = StringBuilder()
        while (true) {
            if (pos >= s.length) throw fail("Unterminated string")
            val c = s[pos++]
            when {
                c == '"' -> return sb.toString()
                c == '\\' -> {
                    if (pos >= s.length) throw fail("Unterminated escape")
                    when (val e = s[pos++]) {
                        '"' -> sb.append('"')
                        '\\' -> sb.append('\\')
                        '/' -> sb.append('/')
                        'b' -> sb.append('\b')
                        'f' -> sb.append('\u000C')
                        'n' -> sb.append('\n')
                        'r' -> sb.append('\r')
                        't' -> sb.append('\t')
                        'u' -> sb.append(readHex4()) // UTF-16 halves: a surrogate pair becomes one code point in the String
                        else -> throw fail("Bad escape '\\$e'")
                    }
                }
                c < ' ' -> throw fail("Control character in a string")
                else -> sb.append(c)
            }
        }
    }

    private fun readHex4(): Char {
        if (pos + 4 > s.length) throw fail("Short \\u escape")
        var v = 0
        for (i in 0 until 4) {
            val d = Character.digit(s[pos + i], 16)
            if (d < 0) throw fail("Bad \\u escape")
            v = v * 16 + d
        }
        pos += 4
        return v.toChar()
    }

    private fun readNumber(): Any {
        val start = pos
        if (peek() == '-') pos++
        when {
            peek() == '0' -> pos++
            peek() in '1'..'9' -> {
                while (peek() in '0'..'9') pos++
            }
            else -> throw fail("Bad number")
        }
        var whole = true
        if (peek() == '.') {
            whole = false
            pos++
            if (peek() !in '0'..'9') throw fail("Bad number")
            while (peek() in '0'..'9') pos++
        }
        if (peek() == 'e' || peek() == 'E') {
            whole = false
            pos++
            if (peek() == '+' || peek() == '-') pos++
            if (peek() !in '0'..'9') throw fail("Bad number")
            while (peek() in '0'..'9') pos++
        }
        val text = s.substring(start, pos)
        return if (whole) text.toLongOrNull() ?: text.toDouble() else text.toDouble()
    }

    private companion object {
        const val END = '\u0000'
    }
}

// Typed reads from parsed objects, used by the models.
@Suppress("UNCHECKED_CAST")
internal fun asObject(v: Any?): Map<String, Any?>? = v as? Map<String, Any?>

internal fun Map<String, Any?>.str(k: String): String? = this[k] as? String
internal fun Map<String, Any?>.string(k: String): String = this[k] as? String ?: ""
internal fun Map<String, Any?>.bool(k: String): Boolean = this[k] as? Boolean ?: false
internal fun Map<String, Any?>.int(k: String): Int = (this[k] as? Number)?.toInt() ?: 0
internal fun Map<String, Any?>.obj(k: String): Map<String, Any?>? = asObject(this[k])
internal fun Map<String, Any?>.strings(k: String): List<String> =
    (this[k] as? List<*>)?.filterIsInstance<String>() ?: emptyList()
internal fun Map<String, Any?>.objects(k: String): List<Map<String, Any?>> =
    (this[k] as? List<*>)?.mapNotNull { asObject(it) } ?: emptyList()
