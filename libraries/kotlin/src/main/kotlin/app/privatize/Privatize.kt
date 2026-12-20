// Privatize API client for Kotlin and Java (JVM 11+). Name the companies your house talks to.
// The JDK's java.net.http.HttpClient and the Kotlin standard library only.
// MIT License. Copyright 2026 The Okay Company.
package app.privatize

import java.io.IOException
import java.net.URI
import java.net.URLEncoder
import java.net.http.HttpClient
import java.net.http.HttpRequest
import java.net.http.HttpResponse
import java.net.http.HttpTimeoutException
import java.nio.charset.StandardCharsets
import java.time.Duration
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import java.time.format.DateTimeParseException
import java.util.UUID
import java.util.concurrent.ThreadLocalRandom

/**
 * The Privatize API.
 *
 * ```kotlin
 * val privatize = Privatize("pvz_live_sk_…")            // or set PRIVATIZE_API_KEY and call Privatize()
 * val d = privatize.lookupDomain("graph.facebook.com")
 * println("${d.company?.name} · ${d.company?.roleLabel}") // Meta · Social network
 * ```
 *
 * Calls block the calling thread; run them on a background thread (or Dispatchers.IO) in apps.
 *
 * @param apiKey Defaults to PRIVATIZE_API_KEY.
 * @param baseUrl Defaults to PRIVATIZE_API_BASE, then the production API ([PrivatizeHosts.DEFAULT_BASE_URL]).
 * @param timeout Per attempt. Default 30 seconds.
 * @param maxRetries Retries after the first try on 429, 500, 502, 503, 504 and network errors. Default 2.
 * @param initialRetryDelay First backoff (doubles each retry, with jitter). Default 500 ms.
 * @param maxRetryDelay Longest backoff. Default 8 seconds.
 * @param maxRetryAfter Longest Retry-After the client waits out before giving up. Default 60 seconds.
 * @param httpClient Your own HttpClient, if you want to share one.
 */
class Privatize @JvmOverloads constructor(
    apiKey: String? = null,
    baseUrl: String? = null,
    val timeout: Duration = Duration.ofSeconds(30),
    val maxRetries: Int = 2,
    val initialRetryDelay: Duration = Duration.ofMillis(500),
    val maxRetryDelay: Duration = Duration.ofSeconds(8),
    val maxRetryAfter: Duration = Duration.ofSeconds(60),
    httpClient: HttpClient? = null,
) {
    private val apiKey: String = apiKey?.takeIf { it.isNotBlank() }
        ?: System.getenv("PRIVATIZE_API_KEY")?.takeIf { it.isNotBlank() }
        ?: throw AuthenticationException(
            null, "missing_key", "No API key.",
            "Pass one to Privatize(\"pvz_…\") or set PRIVATIZE_API_KEY. Get a free key, or try the demo key, at ${PrivatizeHosts.DOCS_URL}.",
        )

    val baseUrl: String = (baseUrl?.takeIf { it.isNotBlank() }
        ?: System.getenv("PRIVATIZE_API_BASE")?.takeIf { it.isNotBlank() }
        ?: PrivatizeHosts.DEFAULT_BASE_URL).trimEnd('/')

    private val http: HttpClient = httpClient ?: HttpClient.newBuilder()
        .connectTimeout(timeout)
        .followRedirects(HttpClient.Redirect.NORMAL)
        .build()

    /** True for pvz_test_ keys: fixed fixture answers, never billed. */
    val testMode: Boolean get() = apiKey.startsWith("pvz_test_")

    override fun toString(): String = "Privatize(baseUrl=$baseUrl, testMode=$testMode)" // never the key

    /** Which company is behind an address, and which lists name it. */
    fun lookupDomain(host: String): Domain {
        if (host.isBlank()) throw local("invalid_host", "That isn't a domain or hostname.", "host")
        val (m, info) = request("GET", "/v1/domain/" + encode(host.trim()))
        return Domain.from(m, info)
    }

    /** Up to 1,000 addresses in one request. Safe to retry: an Idempotency-Key is sent (and reused on retries). */
    @JvmOverloads
    fun lookupDomains(hosts: List<String>, idempotencyKey: String? = null): DomainList {
        if (hosts.isEmpty()) throw local("missing_domains", "Send at least one domain.", "domains")
        if (hosts.size > MAX_BATCH) throw local("too_many_domains", "At most $MAX_BATCH domains a request.", "domains")
        val (m, info) = request(
            "POST", "/v1/domains",
            body = mapOf("domains" to hosts),
            idempotencyKey = idempotencyKey ?: UUID.randomUUID().toString(),
        )
        return DomainList.from(m, info)
    }

    /** Checks a link against public scam, phishing and malware lists. We see the link; for privacy use [checkLinkPrivately]. */
    fun checkLink(url: String): LinkCheck {
        if (url.isBlank()) throw local("missing_url", "Add the link to check.", "url")
        val (m, info) = request("GET", "/v1/check", query = mapOf("url" to url))
        return LinkCheck.from(m, info)
    }

    /**
     * The same answer as [checkLink], but we can't see what you check. The link's host and each parent domain are hashed
     * here (SHA-256); only the first 5 hex characters of a hash are sent, with padding, and the answers are compared here.
     */
    fun checkLinkPrivately(url: String): LinkCheck {
        val candidates = HostNames.linkCandidates(url)
        if (candidates.isEmpty()) throw local("invalid_url", "That isn't a link we can check.", "url")
        val ranges = HashMap<String, HashRange>()
        var last: HashRange? = null
        var match: LinkMatch? = null
        for (name in candidates) {
            val hash = HostNames.sha256Hex(name)
            val prefix = hash.substring(0, 5)
            var range = ranges[prefix]
            if (range == null) {
                range = checkRange(prefix, padding = true)
                ranges[prefix] = range
                last = range
            }
            val suffix = hash.substring(5)
            val hit = range.matches.firstOrNull { it.suffix == suffix && it.lists.isNotEmpty() }
            if (hit != null) {
                match = LinkMatch(name, if (name == candidates[0]) "exact" else "domain", hit.lists)
                break
            }
        }
        val stamp = checkNotNull(last)
        return LinkCheck(
            host = candidates[0],
            verdict = if (match != null) "listed" else "not_listed",
            match = match,
            note = if (match != null) NOTE_LISTED else NOTE_NOT_LISTED,
            isPrivate = true,
            listVersion = stamp.listVersion,
            updatedAt = stamp.updatedAt,
            sources = stamp.sources,
            response = stamp.response,
        )
    }

    /** One hash range: every listed SHA-256 starting with these 5 hex characters (plus padding when asked). */
    @JvmOverloads
    fun checkRange(prefix: String, padding: Boolean = true): HashRange {
        if (!PREFIX.matches(prefix)) throw local("invalid_prefix", "A range prefix is 5 hex characters.", "prefix")
        val (m, info) = request(
            "GET", "/v1/check/range/" + prefix.lowercase(),
            headers = mapOf("Privatize-Padding" to if (padding) "true" else "false"),
        )
        return HashRange.from(m, info)
    }

    /** A company's profile: what it does, what it typically collects, its domains and SDKs. */
    fun getCompany(id: String): Company {
        if (id.isBlank()) throw local("invalid_id", "Pass a company id, like \"meta\".", "id")
        val (m, info) = request("GET", "/v1/company/" + encode(id))
        return Company.from(m, info)
    }

    /** One page of companies, optionally searched ([q]) or filtered by [role]. */
    @JvmOverloads
    fun listCompanies(q: String? = null, role: String? = null, limit: Int? = null, startingAfter: String? = null): CompanyList {
        val (m, info) = request(
            "GET", "/v1/companies",
            query = mapOf("q" to q, "role" to role, "limit" to limit, "starting_after" to startingAfter),
        )
        return CompanyList.from(m, info)
    }

    /** Every company, page after page, fetched as you go: `privatize.companies(role = "ads").forEach { … }`. */
    @JvmOverloads
    fun companies(q: String? = null, role: String? = null, limit: Int? = null, startingAfter: String? = null): Sequence<CompanySummary> =
        sequence {
            var after = startingAfter
            while (true) {
                val page = listCompanies(q, role, limit, after)
                for (c in page.data) yield(c)
                if (!page.hasMore || page.data.isEmpty()) break
                after = page.data.last().id ?: break
            }
        }

    /** Tracking SDKs by package name per ecosystem, with hints for Apple's privacy label and Google's Data safety form. */
    fun sdks(): Sdks {
        val (m, info) = request("GET", "/v1/sdks")
        return Sdks.from(m, info)
    }

    /** The versions of the weekly lists, the company map and the hourly link feed. */
    fun listsVersion(): ListsVersion {
        val (m, info) = request("GET", "/v1/lists/version")
        return ListsVersion.from(m, info)
    }

    // -----------------------------------------------------------------------------------------------------------

    private fun request(
        method: String,
        path: String,
        query: Map<String, Any?> = emptyMap(),
        body: Any? = null,
        headers: Map<String, String> = emptyMap(),
        idempotencyKey: String? = null,
    ): Pair<Map<String, Any?>, ResponseInfo> {
        val qs = query.entries
            .filter { it.value != null && it.value.toString().isNotEmpty() }
            .joinToString("&") { encode(it.key) + "=" + encode(it.value.toString()) }
        val uri = URI.create(baseUrl + path + (if (qs.isEmpty()) "" else "?$qs"))
        val payload = body?.let { Json.write(it) }

        var attempt = 0
        while (true) {
            val canRetry = attempt < maxRetries
            val builder = HttpRequest.newBuilder(uri)
                .timeout(timeout)
                .header("Authorization", "Bearer $apiKey")
                .header("Accept", "application/json")
                .header("User-Agent", USER_AGENT)
            for ((k, v) in headers) builder.header(k, v)
            if (idempotencyKey != null) builder.header("Idempotency-Key", idempotencyKey) // the same key on every retry
            if (payload != null) {
                builder.header("Content-Type", "application/json")
                builder.method(method, HttpRequest.BodyPublishers.ofString(payload, StandardCharsets.UTF_8))
            } else {
                builder.method(method, HttpRequest.BodyPublishers.noBody())
            }

            val response: HttpResponse<String> = try {
                http.send(builder.build(), HttpResponse.BodyHandlers.ofString(StandardCharsets.UTF_8))
            } catch (e: IOException) {
                if (canRetry) {
                    pause(backoff(attempt))
                    attempt++
                    continue
                }
                val timedOut = e is HttpTimeoutException
                throw ApiConnectionException(
                    if (timedOut) "timeout" else "connection_error",
                    if (timedOut) "The request timed out." else "Couldn't reach the Privatize API.",
                    if (timedOut) "No answer within ${timeout.toMillis() / 1000.0} seconds." else (e.message ?: e.javaClass.simpleName),
                    e,
                )
            } catch (e: InterruptedException) {
                Thread.currentThread().interrupt()
                throw ApiConnectionException("interrupted", "The request was interrupted.", null, e)
            }

            val status = response.statusCode()
            val info = responseInfo(response)
            val text = response.body() ?: ""
            if (status in 200..299) {
                val parsed = try {
                    Json.parse(text)
                } catch (e: JsonException) {
                    throw ApiException(status, "invalid_response", "The API's answer wasn't valid JSON.", e.message, info.requestId, raw = text, cause = e)
                }
                val m = asObject(parsed)
                    ?: throw ApiException(status, "invalid_response", "The API's answer wasn't a JSON object.", null, info.requestId, raw = text)
                return m to info
            }
            val problem = try {
                asObject(Json.parse(text))
            } catch (e: JsonException) {
                null
            }
            val wait = retryAfter(response, problem)
            if (status in RETRY_STATUS && canRetry && (wait == null || wait <= maxRetryAfter)) {
                pause(wait ?: backoff(attempt))
                attempt++
                continue
            }
            throw PrivatizeException.fromResponse(status, problem, text, info.requestId, wait)
        }
    }

    private fun backoff(attempt: Int): Duration {
        val base = minOf(maxRetryDelay.toMillis().toDouble(), initialRetryDelay.toMillis() * Math.pow(2.0, attempt.toDouble()))
        val jittered = base * (0.5 + ThreadLocalRandom.current().nextDouble() * 0.5) // so many clients don't retry in step
        return Duration.ofMillis(jittered.toLong())
    }

    private fun pause(d: Duration) {
        try {
            Thread.sleep(d.toMillis())
        } catch (e: InterruptedException) {
            Thread.currentThread().interrupt()
            throw ApiConnectionException("interrupted", "The request was interrupted.", null, e)
        }
    }

    private fun retryAfter(res: HttpResponse<String>, problem: Map<String, Any?>?): Duration? {
        val h = res.headers().firstValue("retry-after").orElse(null)?.trim()
        if (!h.isNullOrEmpty()) {
            val seconds = h.toDoubleOrNull()
            if (seconds != null) return Duration.ofMillis((maxOf(0.0, seconds) * 1000).toLong())
            try {
                val at = ZonedDateTime.parse(h, DateTimeFormatter.RFC_1123_DATE_TIME).toInstant().toEpochMilli()
                return Duration.ofMillis(maxOf(0L, at - System.currentTimeMillis()))
            } catch (e: DateTimeParseException) {
                // fall through to the body
            }
        }
        val body = (problem?.get("retry_after") as? Number)?.toDouble() ?: return null
        return Duration.ofMillis((maxOf(0.0, body) * 1000).toLong())
    }

    private fun responseInfo(res: HttpResponse<String>): ResponseInfo {
        val h = res.headers()
        fun num(name: String): Long? = h.firstValue(name).orElse(null)?.trim()?.toLongOrNull()
        val rl = RateLimit(num("ratelimit-limit"), num("ratelimit-remaining"), num("ratelimit-reset"))
        val rateLimit = if (rl.limit == null && rl.remaining == null && rl.reset == null) null else rl
        return ResponseInfo(res.statusCode(), h.firstValue("privatize-request-id").orElse(null), rateLimit, h.map())
    }

    private fun local(code: String, title: String, param: String) =
        InvalidRequestException(null, code, title, param = param)

    companion object {
        const val VERSION = "0.1.0"
        const val USER_AGENT = "privatize-kotlin/$VERSION"
        const val MAX_BATCH = 1000
        private val RETRY_STATUS = setOf(429, 500, 502, 503, 504)
        private val PREFIX = Regex("^[0-9a-fA-F]{5}$")
        private const val NOTE_LISTED = "On a public scam, phishing or malware list. Lists can be wrong."
        private const val NOTE_NOT_LISTED = "Not on our lists. That doesn't prove it's safe."

        private fun encode(s: String): String = URLEncoder.encode(s, StandardCharsets.UTF_8).replace("+", "%20")
    }
}
