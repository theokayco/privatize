package app.privatize

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertTrue

class JsonTest {
    @Test
    fun parsesEveryKindOfValue() {
        val v = asObject(Json.parse("""{"a":1,"b":-2.5e1,"c":"x","d":true,"e":false,"f":null,"g":[1,"two",{}],"h":{"i":[]}}"""))!!
        assertEquals(1L, v["a"])
        assertEquals(-25.0, v["b"])
        assertEquals("x", v["c"])
        assertEquals(true, v["d"])
        assertEquals(false, v["e"])
        assertTrue(v.containsKey("f"))
        assertNull(v["f"])
        assertEquals(listOf<Any?>(1L, "two", emptyMap<String, Any?>()), v["g"])
        assertEquals(listOf("a", "b", "c", "d", "e", "f", "g", "h"), v.keys.toList(), "keeps key order")
    }

    @Test
    fun readsEscapesAndSurrogatePairs() {
        assertEquals("q\" b\\ s/ \b\u000C\n\r\t é 😀", Json.parse("\"q\\\" b\\\\ s\\/ \\b\\f\\n\\r\\t \\u00e9 \\ud83d\\ude00\""))
        assertEquals("München", Json.parse("\"München\""))
    }

    @Test
    fun bigNumbersBecomeDoubles() {
        assertEquals(9223372036854775807L, Json.parse("9223372036854775807"))
        assertTrue(Json.parse("92233720368547758070") is Double)
        assertEquals(0L, Json.parse("0"))
        assertEquals(0.5, Json.parse(" 0.5 "))
    }

    @Test
    fun refusesWhatIsNotJson() {
        for (bad in listOf("", "{", "[1,]", "{\"a\" 1}", "01", "1.", "-", "tru", "\"abc", "\"a\nb\"", "\"\\x\"", "\"\\u12\"", "{} x", "{'a':1}", "NaN")) {
            val e = assertFailsWith<JsonException>(bad) { Json.parse(bad) }
            assertTrue(e.message!!.contains("position"), e.message)
        }
    }

    @Test
    fun writesWhatItReads() {
        val value = mapOf("domains" to listOf("a.com", "b\"c"), "n" to 3, "x" to 1.5, "t" to true, "z" to null, "ctl" to "\u0001")
        val text = Json.write(value)
        assertEquals("""{"domains":["a.com","b\"c"],"n":3,"x":1.5,"t":true,"z":null,"ctl":"\u0001"}""", text)
        assertEquals(mapOf<String, Any?>("domains" to listOf("a.com", "b\"c"), "n" to 3L, "x" to 1.5, "t" to true, "z" to null, "ctl" to "\u0001"), Json.parse(text))
    }
}
