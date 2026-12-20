// Errors from the Privatize API, built from RFC 9457 problem details (application/problem+json).
// MIT License. Copyright 2026 The Okay Company.
package app.privatize

import java.time.Duration

private val RATE_LIMIT_CODES = setOf("rate_limited", "test_limit", "fair_use")
private val CREDIT_CODES = setOf("insufficient_credit", "spend_cap_reached")
private val KEY_CODES = setOf("invalid_key", "missing_key")

private fun errorMessage(code: String, title: String, detail: String?, requestId: String?): String {
    val tail = listOfNotNull(code, requestId?.let { "request $it" }).joinToString(", ")
    return listOfNotNull(title, detail).joinToString(" ") + " [$tail]"
}

/**
 * Every error this library throws is a PrivatizeException (or one of its subclasses below).
 *
 * @property status HTTP status, or null when no answer came back (network, timeout) or the library caught it before sending.
 * @property code Stable machine-readable code, like "invalid_key" or "rate_limited".
 * @property title One plain sentence.
 * @property detail What to do about it.
 * @property requestId Privatize-Request-Id: quote it when you write to us.
 * @property docUrl The problem's `type`: a link to this error's documentation.
 * @property retryAfter How long the API asked you to wait, if it said.
 */
open class PrivatizeException(
    val status: Int?,
    val code: String,
    val title: String,
    val detail: String? = null,
    val requestId: String? = null,
    val docUrl: String? = null,
    val param: String? = null,
    val retryAfter: Duration? = null,
    val raw: Any? = null,
    cause: Throwable? = null,
) : RuntimeException(errorMessage(code, title, detail, requestId), cause) {
    /** The problem's `type` (same as [docUrl]). */
    val type: String? get() = docUrl

    /** Too many requests (also the daily test-key and CLI fair-use limits). Wait [retryAfter]. */
    val isRateLimited: Boolean get() = status == 429 || code in RATE_LIMIT_CODES

    /** The free allowance is used up and there's no credit left, or the account's spend cap was reached. */
    val isInsufficientCredit: Boolean get() = code in CREDIT_CODES

    /** The key is missing, unknown, mistyped or revoked. */
    val isInvalidKey: Boolean get() = code in KEY_CODES

    companion object {
        /** Builds the right subclass from a problem+json body (or whatever came back). */
        @JvmStatic
        fun fromResponse(status: Int, problem: Map<String, Any?>?, rawBody: String?, headerRequestId: String?, retryAfter: Duration?): PrivatizeException {
            val p = problem ?: emptyMap()
            val code = p.str("code") ?: "http_$status"
            val title = p.str("title") ?: "The API answered with HTTP $status."
            val detail = p.str("detail")
            val requestId = p.str("request_id") ?: headerRequestId
            val docUrl = p.str("type")
            val param = p.str("param")
            val raw: Any? = problem ?: rawBody
            return when {
                status == 400 || status == 413 -> InvalidRequestException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw)
                status == 401 -> AuthenticationException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw)
                status == 402 -> InsufficientCreditException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw)
                status == 403 -> PermissionDeniedException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw)
                status == 404 -> NotFoundException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw)
                status == 409 -> ConflictException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw)
                status == 429 -> RateLimitException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw)
                status >= 500 -> ApiException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw)
                else -> PrivatizeException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw)
            }
        }
    }
}

/** 400 or 413: the request itself needs fixing (also thrown before sending, with status null). */
class InvalidRequestException(
    status: Int?, code: String, title: String, detail: String? = null, requestId: String? = null, docUrl: String? = null,
    param: String? = null, retryAfter: Duration? = null, raw: Any? = null, cause: Throwable? = null,
) : PrivatizeException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw, cause)

/** 401: missing, unknown or revoked key. */
class AuthenticationException(
    status: Int?, code: String, title: String, detail: String? = null, requestId: String? = null, docUrl: String? = null,
    param: String? = null, retryAfter: Duration? = null, raw: Any? = null, cause: Throwable? = null,
) : PrivatizeException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw, cause)

/** 402: free allowance used and no credit, or spend cap reached. */
class InsufficientCreditException(
    status: Int?, code: String, title: String, detail: String? = null, requestId: String? = null, docUrl: String? = null,
    param: String? = null, retryAfter: Duration? = null, raw: Any? = null, cause: Throwable? = null,
) : PrivatizeException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw, cause)

/** 403: this key can't be used here (demo key on a paid endpoint, secret key in a browser, wrong site). */
class PermissionDeniedException(
    status: Int?, code: String, title: String, detail: String? = null, requestId: String? = null, docUrl: String? = null,
    param: String? = null, retryAfter: Duration? = null, raw: Any? = null, cause: Throwable? = null,
) : PrivatizeException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw, cause)

/** 404: no such company or endpoint. */
class NotFoundException(
    status: Int?, code: String, title: String, detail: String? = null, requestId: String? = null, docUrl: String? = null,
    param: String? = null, retryAfter: Duration? = null, raw: Any? = null, cause: Throwable? = null,
) : PrivatizeException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw, cause)

/** 409: an Idempotency-Key was reused with a different body. */
class ConflictException(
    status: Int?, code: String, title: String, detail: String? = null, requestId: String? = null, docUrl: String? = null,
    param: String? = null, retryAfter: Duration? = null, raw: Any? = null, cause: Throwable? = null,
) : PrivatizeException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw, cause)

/** 429: too many requests. Retried for you; this is thrown once retries run out. */
class RateLimitException(
    status: Int?, code: String, title: String, detail: String? = null, requestId: String? = null, docUrl: String? = null,
    param: String? = null, retryAfter: Duration? = null, raw: Any? = null, cause: Throwable? = null,
) : PrivatizeException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw, cause)

/** 5xx: something went wrong on our side. Retried for you. */
class ApiException(
    status: Int?, code: String, title: String, detail: String? = null, requestId: String? = null, docUrl: String? = null,
    param: String? = null, retryAfter: Duration? = null, raw: Any? = null, cause: Throwable? = null,
) : PrivatizeException(status, code, title, detail, requestId, docUrl, param, retryAfter, raw, cause)

/** No answer: the network failed or the request timed out ("connection_error" or "timeout"). Retried for you. */
class ApiConnectionException(
    code: String, title: String, detail: String? = null, cause: Throwable? = null,
) : PrivatizeException(null, code, title, detail, null, null, null, null, null, cause)
