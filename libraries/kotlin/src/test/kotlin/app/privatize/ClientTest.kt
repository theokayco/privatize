// Unit tests against a local mock of the API (com.sun.net.httpserver, part of the JDK).
package app.privatize

import com.sun.net.httpserver.HttpExchange
import com.sun.net.httpserver.HttpServer
import java.io.File
import java.net.InetSocketAddress
import java.net.URLDecoder
import java.nio.charset.StandardCharsets
import java.time.Duration
import java.util.Collections
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.ConcurrentLinkedDeque
import java.util.concurrent.Executors
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ClientTest {
    private data class Logged(val method: String, val path: String, val query: Map<String, String>, val headers: Map<String, String>, val body: String)
    private sealed class Scripted {
        data class Respond(val status: Int, val body: String, val headers: Map<String, String> = emptyMap()) : Scripted()
        object Drop : Scripted()
        object Hang : Scripted()
    }

    private lateinit var server: HttpServer
    private lateinit var base: String
    private val log: MutableList<Logged> = Collections.synchronizedList(mutableListOf())
    private val script = ConcurrentHashMap<String, ConcurrentLinkedDeque<Scripted>>()
    @Volatile private var padTrap: String? = null

    private val listed = mapOf("scam.example.com" to listOf("scam"), "phish.example.org" to listOf("phishing"))
    private val stamp = mapOf("list_version" to "2026-12-14", "updated_at" to "2026-12-20T14:00:00Z", "sources" to listOf(mapOf("name" to "Test")))
    private val companies = listOf("a", "b", "c", "d", "e").map {
        mapOf("id" to it, "name" to it.uppercase(), "parent" to null, "role" to "ads", "role_label" to "Ad network", "risk" to "high", "rated" to true, "url" to "/v1/company/$it")
    }

    private fun problem(status: Int, code: String, extra: Map<String, Any?> = emptyMap()): String = Json.write(
        mapOf("type" to "https://developer.example/docs/errors#$code", "title" to "Title for $code.", "status" to status, "code" to code,
            "detail" to "Detail.", "request_id" to "req_p${log.size}") + extra,
    )

    private fun queue(path: String, vararg items: Scripted) {
        script.getOrPut(path) { ConcurrentLinkedDeque() }.addAll(items)
    }

    private fun send(ex: HttpExchange, status: Int, body: String, headers: Map<String, String> = emptyMap()) {
        val h = ex.responseHeaders
        h.set("Content-Type", if (status >= 400) "application/problem+json" else "application/json")
        h.set("Privatize-Request-Id", "req_${log.size}")
        h.set("RateLimit-Limit", "100")
        h.set("RateLimit-Remaining", "99")
        h.set("RateLimit-Reset", "42")
        for ((k, v) in headers) h.set(k, v)
        val bytes = body.toByteArray(StandardCharsets.UTF_8)
        ex.sendResponseHeaders(status, bytes.size.toLong())
        ex.responseBody.use { it.write(bytes) }
    }

    private fun handle(ex: HttpExchange) {
        val body = ex.requestBody.readBytes().toString(StandardCharsets.UTF_8)
        val path = ex.requestURI.path
        val query = (ex.requestURI.rawQuery ?: "").split("&").filter { it.isNotEmpty() }.associate {
            val i = it.indexOf('=')
            URLDecoder.decode(it.substring(0, i), StandardCharsets.UTF_8) to URLDecoder.decode(it.substring(i + 1), StandardCharsets.UTF_8)
        }
        val headers = ex.requestHeaders.entries.associate { it.key.lowercase() to it.value.joinToString(",") }
        log.add(Logged(ex.requestMethod, path, query, headers, body))

        when (val queued = script[path]?.pollFirst()) {
            is Scripted.Respond -> return send(ex, queued.status, queued.body, queued.headers)
            Scripted.Drop -> {
                try {
                    ex.sendResponseHeaders(200, 100) // promise 100 bytes, send none: the client sees a broken connection
                    ex.responseBody.close()
                } catch (e: Exception) {
                    // expected
                }
                ex.close()
                return
            }
            Scripted.Hang -> {
                Thread.sleep(2000)
                ex.close()
                return
            }
            null -> Unit
        }

        when {
            path.startsWith("/v1/domain/") -> {
                val host = path.removePrefix("/v1/domain/")
                send(ex, 200, Json.write(mapOf(
                    "object" to "domain", "host" to host, "data_collector" to true, "kind" to "data_collector", "lists" to listOf("data_collectors"),
                    "match" to mapOf("list" to "data_collectors", "name" to host, "match" to "exact"),
                    "company" to mapOf("id" to "meta", "name" to "Meta", "parent" to null, "role" to "social", "role_label" to "Social network", "risk" to "high", "rated" to true, "url" to "/v1/company/meta"),
                ) + stamp))
            }
            path == "/v1/domains" -> {
                val d = (asObject(Json.parse(body))!!["domains"] as List<*>).map { it as String }
                send(ex, 200, Json.write(mapOf("object" to "list", "count" to d.size, "counted" to d.size, "data" to d.map { mapOf("host" to it, "kind" to "unlisted") }) + stamp))
            }
            path.startsWith("/v1/check/range/") -> {
                val prefix = path.removePrefix("/v1/check/range/")
                val matches = listed.map { (n, lists) -> HostNames.sha256Hex(n) to lists }
                    .filter { it.first.startsWith(prefix) }
                    .map { mapOf("suffix" to it.first.substring(5), "lists" to it.second) }
                    .toMutableList()
                matches.add(mapOf("suffix" to "0".repeat(59), "lists" to emptyList<String>())) // padding
                padTrap?.let { matches.add(mapOf("suffix" to HostNames.sha256Hex(it).substring(5), "lists" to emptyList<String>())) }
                send(ex, 200, Json.write(mapOf("object" to "hash_range", "prefix" to prefix, "hash" to "sha256", "padded" to true, "count" to matches.size, "matches" to matches) + stamp))
            }
            path == "/v1/companies" -> {
                val limit = query["limit"]?.toInt() ?: 100
                val after = query["starting_after"]
                val start = if (after != null) companies.indexOfFirst { it["id"] == after } + 1 else 0
                val data = companies.subList(start, minOf(companies.size, start + limit))
                send(ex, 200, Json.write(mapOf("object" to "list", "data" to data, "has_more" to (start + limit < companies.size)) + stamp))
            }
            path == "/v1/check" -> send(ex, 200, Json.write(mapOf("object" to "link_check", "host" to query["url"], "verdict" to "not_listed", "match" to null, "note" to "n") + stamp))
            else -> send(ex, 404, problem(404, "not_found"))
        }
    }

    @BeforeTest
    fun start() {
        server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/") { ex ->
            try {
                handle(ex)
            } catch (e: Exception) {
                ex.close()
            }
        }
        server.executor = Executors.newCachedThreadPool()
        server.start()
        base = "http://127.0.0.1:${server.address.port}"
    }

    @AfterTest
    fun stop() = server.stop(0)

    private fun client(maxRetries: Int = 2, initialRetryDelay: Duration = Duration.ofMillis(5), timeout: Duration = Duration.ofSeconds(10), baseUrl: String = base) =
        Privatize("pvz_test_sk_unit", baseUrl, timeout = timeout, maxRetries = maxRetries, initialRetryDelay = initialRetryDelay)

    @Test
    fun sendsKeyAndUserAgentAndExposesRequestIdAndRateLimits() {
        val c = client()
        val d = c.lookupDomain("graph.facebook.com")
        assertEquals("Meta", d.company?.name)
        assertEquals("Social network", d.company?.roleLabel)
        assertEquals("2026-12-14", d.listVersion)
        assertEquals("Test", d.sources.single().name)
        assertEquals("req_1", d.response?.requestId)
        assertEquals(RateLimit(100L, 99L, 42L), d.response?.rateLimit)
        assertEquals("Bearer pvz_test_sk_unit", log[0].headers["authorization"])
        assertEquals("privatize-kotlin/${Privatize.VERSION}", log[0].headers["user-agent"])
        assertTrue(c.testMode)
        assertFalse(c.toString().contains("pvz_test_sk_unit"), "the key stays out of toString")
    }

    @Test
    fun problemJsonBecomesAPrivatizeExceptionWithEveryField() {
        queue("/v1/domain/x.com", Scripted.Respond(402, problem(402, "insufficient_credit")))
        val e = assertFailsWith<InsufficientCreditException> { client().lookupDomain("x.com") }
        assertEquals(402, e.status)
        assertEquals("insufficient_credit", e.code)
        assertEquals("Title for insufficient_credit.", e.title)
        assertEquals("Detail.", e.detail)
        assertEquals("req_p0", e.requestId)
        assertEquals("https://developer.example/docs/errors#insufficient_credit", e.docUrl)
        assertTrue(e.isInsufficientCredit)
        assertFalse(e.isRateLimited)
        assertEquals(1, log.size, "4xx other than 429 is never retried")
    }

    @Test
    fun invalidKeyIsNotRetried() {
        queue("/v1/domain/x.com", Scripted.Respond(401, problem(401, "invalid_key")))
        val e = assertFailsWith<AuthenticationException> { client().lookupDomain("x.com") }
        assertTrue(e.isInvalidKey)
        assertEquals(1, log.size)
    }

    @Test
    fun aBodyThatIsNotJsonStillGivesAUsefulError() {
        queue("/v1/domain/x.com", Scripted.Respond(502, "<html>", mapOf("Content-Type" to "text/html")))
        val e = assertFailsWith<ApiException> { client(maxRetries = 0).lookupDomain("x.com") }
        assertEquals("http_502", e.code)
        assertEquals("<html>", e.raw)
    }

    @Test
    fun retries5xxWithBackoffThenSucceeds() {
        queue("/v1/domain/x.com", *listOf(500, 502, 503, 504).map { Scripted.Respond(it, problem(it, "internal_error")) }.toTypedArray())
        val d = client(maxRetries = 4).lookupDomain("x.com")
        assertEquals("x.com", d.host)
        assertEquals(5, log.size)
    }

    @Test
    fun givesUpAfterMaxRetries() {
        queue("/v1/domain/x.com", *(1..4).map { Scripted.Respond(503, problem(503, "unavailable")) }.toTypedArray())
        val e = assertFailsWith<ApiException> { client(maxRetries = 2).lookupDomain("x.com") }
        assertEquals(503, e.status)
        assertEquals(3, log.size)
    }

    @Test
    fun rateLimitHonoursRetryAfterInBodyAndHeader() {
        queue(
            "/v1/domain/x.com",
            Scripted.Respond(429, problem(429, "rate_limited", mapOf("retry_after" to 0.3))),
            Scripted.Respond(429, problem(429, "rate_limited"), mapOf("Retry-After" to "1")),
        )
        val t0 = System.nanoTime()
        client(initialRetryDelay = Duration.ofMillis(1)).lookupDomain("x.com")
        val waitedMs = (System.nanoTime() - t0) / 1_000_000
        assertEquals(3, log.size)
        assertTrue(waitedMs >= 1250, "waited $waitedMs ms, expected at least 1.3 s")
    }

    @Test
    fun rateLimitThatOutlastsRetriesIsARateLimitException() {
        queue("/v1/domain/x.com", Scripted.Respond(429, problem(429, "rate_limited", mapOf("retry_after" to 60))))
        val e = assertFailsWith<RateLimitException> { client(maxRetries = 0).lookupDomain("x.com") }
        assertTrue(e.isRateLimited)
        assertEquals(Duration.ofSeconds(60), e.retryAfter)
    }

    @Test
    fun networkErrorsAreRetried() {
        queue("/v1/domain/x.com", Scripted.Drop, Scripted.Drop)
        val d = client().lookupDomain("x.com")
        assertEquals("x.com", d.host)
        assertEquals(3, log.size)
    }

    @Test
    fun networkErrorsThatPersistBecomeApiConnectionException() {
        val e = assertFailsWith<ApiConnectionException> {
            client(maxRetries = 1, initialRetryDelay = Duration.ofMillis(1), baseUrl = "http://127.0.0.1:1").lookupDomain("x.com")
        }
        assertEquals("connection_error", e.code)
        assertNull(e.status)
    }

    @Test
    fun timeoutsBecomeApiConnectionExceptionWithCodeTimeout() {
        queue("/v1/domain/x.com", Scripted.Hang)
        val e = assertFailsWith<ApiConnectionException> { client(maxRetries = 0, timeout = Duration.ofMillis(200)).lookupDomain("x.com") }
        assertEquals("timeout", e.code)
    }

    @Test
    fun lookupDomainsSendsAnIdempotencyKeyAndReusesItOnEveryRetry() {
        queue("/v1/domains", Scripted.Respond(500, problem(500, "internal_error")), Scripted.Drop)
        val c = client()
        val r = c.lookupDomains(listOf("a.com", "b.com"))
        assertEquals(2, r.count)
        assertEquals(listOf("a.com", "b.com"), r.data.map { it.host })
        assertEquals(3, log.size)
        val keys = log.map { it.headers["idempotency-key"] }
        assertTrue((keys[0]?.length ?: 0) >= 16)
        assertTrue(keys.all { it == keys[0] }, "same key on every attempt")
        assertEquals(mapOf<String, Any?>("domains" to listOf("a.com", "b.com")), Json.parse(log[0].body))
        c.lookupDomains(listOf("a.com"), idempotencyKey = "mine-1")
        assertEquals("mine-1", log.last().headers["idempotency-key"])
    }

    @Test
    fun lookupDomainsChecksTheBatchSizeBeforeSending() {
        val c = client()
        assertEquals("missing_domains", assertFailsWith<InvalidRequestException> { c.lookupDomains(emptyList()) }.code)
        val e = assertFailsWith<InvalidRequestException> { c.lookupDomains(List(1001) { "a.com" }) }
        assertEquals("too_many_domains", e.code)
        assertNull(e.status)
        assertEquals(0, log.size)
    }

    @Test
    fun checkLinkPrivatelyFindsAListedParentDomainAndSendsOnlyHashPrefixes() {
        val r = client().checkLinkPrivately("https://login.a.scam.example.com/pay?x=1")
        assertEquals("login.a.scam.example.com", r.host)
        assertEquals("listed", r.verdict)
        assertTrue(r.listed)
        assertEquals(LinkMatch("scam.example.com", "domain", listOf("scam")), r.match)
        assertTrue(r.isPrivate)
        assertEquals("2026-12-14", r.listVersion)
        assertNotNull(r.response?.requestId)
        for (l in log) {
            assertTrue(Regex("^/v1/check/range/[0-9a-f]{5}$").matches(l.path), l.path)
            assertEquals("true", l.headers["privatize-padding"])
            assertFalse(l.toString().contains("example.com"), "the link never leaves this machine")
        }
        assertEquals(3, log.size, "stops at the first (most specific) listed name")
    }

    @Test
    fun checkLinkPrivatelyExactNotListedAndPaddingIsNeverAMatch() {
        val c = client()
        assertEquals(LinkMatch("phish.example.org", "exact", listOf("phishing")), c.checkLinkPrivately("phish.example.org").match)
        log.clear()
        padTrap = "clean.example.net"
        val clean = c.checkLinkPrivately("https://clean.example.net/")
        assertEquals("not_listed", clean.verdict)
        assertNull(clean.match)
        assertEquals(2, log.size)
        assertEquals("invalid_url", assertFailsWith<InvalidRequestException> { c.checkLinkPrivately("not a link") }.code)
    }

    @Test
    fun listCompaniesOnePageOrEveryCompany() {
        val c = client()
        val page = c.listCompanies(role = "ads", limit = 2)
        assertEquals(listOf("a", "b"), page.data.map { it.id })
        assertTrue(page.hasMore)
        assertEquals("ads", log[0].query["role"])
        log.clear()
        assertEquals(listOf("a", "b", "c", "d", "e"), c.companies(limit = 2).map { it.id }.toList())
        assertEquals(listOf(null, "b", "d"), log.map { it.query["starting_after"] })
        log.clear()
        assertEquals(listOf("a", "b", "c"), c.companies(limit = 2).take(3).map { it.id }.toList())
        assertEquals(2, log.size, "fetches pages only as needed")
    }

    @Test
    fun checkLinkSendsTheLinkAsAQueryParameter() {
        val r = client().checkLink("https://example.com/a b")
        assertEquals("not_listed", r.verdict)
        assertFalse(r.isPrivate)
        assertEquals("https://example.com/a b", log[0].query["url"])
    }

    @Test
    fun linkCandidatesMatchTheReference() {
        // tools/fixtures/parity-mini.json is written by tools/make-parity.mjs from lists/lib/lookup.mjs.
        val file = File("../tools/fixtures/parity-mini.json")
        if (!file.exists()) return
        val cases = Json.parse(file.readText()) as List<*>
        for (case in cases) {
            val m = asObject(case)!!
            val input = m["input"] as String
            @Suppress("UNCHECKED_CAST")
            val expected = m["candidates"] as List<String>
            assertEquals(expected, HostNames.linkCandidates(input), input)
        }
    }
}
