// Typed answers. They follow openapi/openapi.json (components.schemas). Field names are the API's, in camelCase.
// Every data answer carries listVersion, updatedAt and sources (which lists answered), and `response` (request id,
// status, rate limits) for answers that came straight from the API.
// MIT License. Copyright 2026 The Okay Company.
package app.privatize

/** Rate-limit headers of a response (RateLimit-Limit / -Remaining / -Reset; reset in seconds). */
data class RateLimit(val limit: Long?, val remaining: Long?, val reset: Long?)

/** About the HTTP response an answer came from. [requestId] is Privatize-Request-Id: quote it when you write to us. */
data class ResponseInfo(
    val statusCode: Int,
    val requestId: String?,
    val rateLimit: RateLimit?,
    val headers: Map<String, List<String>> = emptyMap(),
)

/** A source of the lists. */
data class Source(val name: String, val url: String?, val license: String?, val usedFor: List<String>, val list: String?) {
    internal companion object {
        fun from(m: Map<String, Any?>) = Source(m.string("name"), m.str("url"), m.str("license"), m.strings("used_for"), m.str("list"))
        fun all(m: Map<String, Any?>) = m.objects("sources").map { from(it) }
    }
}

/**
 * A company, in short.
 * @property role One of social, ads, exchange, broker, location, attribution, analytics, replay, messaging, measurement,
 *   crash, apple, applelocation, scam, service, other.
 * @property risk "high", "medium", "low" or null: Privatize's rating of this kind of service, not a finding about the company.
 */
data class CompanySummary(
    val id: String?,
    val name: String,
    val parent: String?,
    val role: String,
    val roleLabel: String,
    val risk: String?,
    val rated: Boolean,
    val url: String?,
) {
    internal companion object {
        fun from(m: Map<String, Any?>) = CompanySummary(
            m.str("id"), m.string("name"), m.str("parent"), m.string("role"), m.string("role_label"), m.str("risk"),
            m.bool("rated"), m.str("url"),
        )
    }
}

/** Which list named an address, and whether it named this exact name or a parent domain ("exact" or "domain"). */
data class DomainMatch(val list: String, val name: String, val match: String)

/** Which name the company was found by ("exact" or "domain"). */
data class CompanyMatch(val name: String, val match: String)

/**
 * Who is behind an address.
 * @property kind data_collector, scam, adult, gambling, service, unlisted or protected.
 * @property lists Any of data_collectors, scam, adult, gambling.
 * @property error Set (to "invalid_host") only inside a batch, for a name that isn't a hostname.
 */
data class Domain(
    val host: String,
    val dataCollector: Boolean,
    val kind: String,
    val lists: List<String>,
    val match: DomainMatch?,
    val company: CompanySummary?,
    val companyMatch: CompanyMatch?,
    val listVersion: String,
    val updatedAt: String,
    val sources: List<Source>,
    val error: String? = null,
    val response: ResponseInfo? = null,
) {
    internal companion object {
        fun from(m: Map<String, Any?>, response: ResponseInfo?) = Domain(
            host = m.string("host"),
            dataCollector = m.bool("data_collector"),
            kind = m.string("kind"),
            lists = m.strings("lists"),
            match = m.obj("match")?.let { DomainMatch(it.string("list"), it.string("name"), it.string("match")) },
            company = m.obj("company")?.let { CompanySummary.from(it) },
            companyMatch = m.obj("company_match")?.let { CompanyMatch(it.string("name"), it.string("match")) },
            listVersion = m.string("list_version"),
            updatedAt = m.string("updated_at"),
            sources = Source.all(m),
            error = m.str("error"),
            response = response,
        )
    }
}

/** Answers for many addresses. [counted] is how many lookups this request was charged (0 on an idempotent replay). */
data class DomainList(
    val count: Int,
    val counted: Int,
    val data: List<Domain>,
    val listVersion: String,
    val updatedAt: String,
    val sources: List<Source>,
    val response: ResponseInfo? = null,
) {
    internal companion object {
        fun from(m: Map<String, Any?>, response: ResponseInfo?) = DomainList(
            m.int("count"), m.int("counted"), m.objects("data").map { Domain.from(it, null) },
            m.string("list_version"), m.string("updated_at"), Source.all(m), response,
        )
    }
}

/** A company's profile: what it does, what it typically collects, its domains and SDKs. */
data class Company(
    val id: String,
    val name: String,
    val parent: String?,
    val dataCollector: Boolean,
    val role: String,
    val roleLabel: String,
    val risk: String?,
    val rated: Boolean,
    val does: String,
    val typicallyCollects: List<String>,
    val domains: List<String>,
    val sdks: List<String>,
    val listVersion: String,
    val updatedAt: String,
    val sources: List<Source>,
    val response: ResponseInfo? = null,
) {
    internal companion object {
        fun from(m: Map<String, Any?>, response: ResponseInfo?) = Company(
            m.string("id"), m.string("name"), m.str("parent"), m.bool("data_collector"), m.string("role"),
            m.string("role_label"), m.str("risk"), m.bool("rated"), m.string("does"), m.strings("typically_collects"),
            m.strings("domains"), m.strings("sdks"), m.string("list_version"), m.string("updated_at"), Source.all(m), response,
        )
    }
}

/** One page of companies. Use [Privatize.companies] to go through every page. */
data class CompanyList(
    val data: List<CompanySummary>,
    val hasMore: Boolean,
    val listVersion: String,
    val updatedAt: String,
    val sources: List<Source>,
    val response: ResponseInfo? = null,
) {
    internal companion object {
        fun from(m: Map<String, Any?>, response: ResponseInfo?) = CompanyList(
            m.objects("data").map { CompanySummary.from(it) }, m.bool("has_more"),
            m.string("list_version"), m.string("updated_at"), Source.all(m), response,
        )
    }
}

/** The name that was listed, whether it was the link's own host ("exact") or a parent domain ("domain"), and which lists. */
data class LinkMatch(val name: String, val match: String, val lists: List<String>)

/**
 * A link check. [verdict] is "listed" or "not_listed". [isPrivate] is true when it came from [Privatize.checkLinkPrivately].
 */
data class LinkCheck(
    val host: String,
    val verdict: String,
    val match: LinkMatch?,
    val note: String,
    val isPrivate: Boolean,
    val listVersion: String,
    val updatedAt: String,
    val sources: List<Source>,
    val response: ResponseInfo? = null,
) {
    /** True when the link is on a public scam, phishing or malware list. */
    val listed: Boolean get() = verdict == "listed"

    internal companion object {
        fun from(m: Map<String, Any?>, response: ResponseInfo?) = LinkCheck(
            m.string("host"), m.string("verdict"),
            m.obj("match")?.let { LinkMatch(it.string("name"), it.string("match"), it.strings("lists")) },
            m.string("note"), false, m.string("list_version"), m.string("updated_at"), Source.all(m), response,
        )
    }
}

/** One entry of a hash range: the other 59 hex characters, and its lists (empty for padding). */
data class HashMatch(val suffix: String, val lists: List<String>)

/** Every listed SHA-256 that starts with [prefix], plus padding entries when asked. */
data class HashRange(
    val prefix: String,
    val hash: String,
    val padded: Boolean,
    val count: Int,
    val matches: List<HashMatch>,
    val listVersion: String,
    val updatedAt: String,
    val sources: List<Source>,
    val response: ResponseInfo? = null,
) {
    internal companion object {
        fun from(m: Map<String, Any?>, response: ResponseInfo?) = HashRange(
            m.string("prefix"), m.string("hash"), m.bool("padded"), m.int("count"),
            m.objects("matches").map { HashMatch(it.string("suffix"), it.strings("lists")) },
            m.string("list_version"), m.string("updated_at"), Source.all(m), response,
        )
    }
}

/** RFC 9457 problem details, as the API sends them. */
data class Problem(
    val type: String,
    val title: String,
    val status: Int,
    val code: String,
    val detail: String?,
    val requestId: String?,
    val param: String?,
    val retryAfter: Double?,
) {
    companion object {
        @JvmStatic
        fun from(m: Map<String, Any?>) = Problem(
            m.string("type"), m.string("title"), m.int("status"), m.string("code"), m.str("detail"), m.str("request_id"),
            m.str("param"), (m["retry_after"] as? Number)?.toDouble(),
        )
    }
}

/** The versions of the weekly lists, the company map and the hourly link feed. */
data class ListsVersion(
    val listVersion: String,
    val mapVersion: String,
    val updatedAt: String,
    val sources: List<Source>,
    val linkFeedVersion: String?,
    val linkFeedUpdatedAt: String?,
    val snapshot: String?,
    val response: ResponseInfo? = null,
) {
    internal companion object {
        fun from(m: Map<String, Any?>, response: ResponseInfo?): ListsVersion {
            val feed = m.obj("link_feed")
            return ListsVersion(
                m.string("list_version"), m.string("map_version"), m.string("updated_at"), Source.all(m),
                feed?.str("version"), feed?.str("updated_at"), m.str("snapshot"), response,
            )
        }
    }
}

/**
 * Tracking SDKs by package name per ecosystem, with hints for Apple's privacy label and Google's Data safety form.
 * [sdks] entries keep the API's shape: id, company, name, and a list of package names per ecosystem (npm, cocoapods, …).
 */
data class Sdks(
    val sdks: List<Map<String, Any?>>,
    val hintsByRole: Map<String, Any?>,
    val license: String?,
    val listVersion: String,
    val mapVersion: String?,
    val updatedAt: String,
    val sources: List<Source>,
    val response: ResponseInfo? = null,
) {
    internal companion object {
        fun from(m: Map<String, Any?>, response: ResponseInfo?) = Sdks(
            m.objects("sdks"), m.obj("hints_by_role") ?: emptyMap(), m.str("license"), m.string("list_version"),
            m.str("map_version"), m.string("updated_at"), Source.all(m), response,
        )
    }
}
