// Errors from the Privatize API, built from RFC 9457 problem details (application/problem+json).
// MIT License. Copyright 2026 The Okay Company.
import Foundation

/// Every error this library throws (cancellation aside) is a PrivatizeError.
public struct PrivatizeError: Error, LocalizedError, Sendable, Hashable {
    /// HTTP status, or nil when no answer came back (network, timeout) or the library caught it before sending.
    public var status: Int?
    /// Stable machine-readable code, e.g. "invalid_key", "rate_limited", "connection_error", "timeout".
    public var code: String
    /// One plain sentence.
    public var title: String
    /// What to do about it.
    public var detail: String?
    /// Privatize-Request-Id: quote it when you write to us.
    public var requestID: String?
    /// The problem's `type`: a link to this error's documentation.
    public var docURL: String?
    public var param: String?
    /// Seconds the API asked you to wait, if it said.
    public var retryAfter: Double?
    public var headers: [String: String]

    public init(status: Int? = nil, code: String, title: String, detail: String? = nil, requestID: String? = nil,
                docURL: String? = nil, param: String? = nil, retryAfter: Double? = nil, headers: [String: String] = [:]) {
        self.status = status; self.code = code; self.title = title; self.detail = detail; self.requestID = requestID
        self.docURL = docURL; self.param = param; self.retryAfter = retryAfter; self.headers = headers
    }

    static let rateLimitCodes: Set<String> = ["rate_limited", "test_limit", "fair_use"]
    static let creditCodes: Set<String> = ["insufficient_credit", "spend_cap_reached"]
    static let keyCodes: Set<String> = ["invalid_key", "missing_key"]

    /// Too many requests (also the daily test-key and CLI fair-use limits). Wait `retryAfter` seconds.
    public var isRateLimited: Bool { status == 429 || Self.rateLimitCodes.contains(code) }
    /// The free allowance is used up and there's no credit left, or the account's spend cap was reached.
    public var isInsufficientCredit: Bool { Self.creditCodes.contains(code) }
    /// The key is missing, unknown, mistyped or revoked.
    public var isInvalidKey: Bool { Self.keyCodes.contains(code) }
    /// No answer came back: the network failed or the request timed out.
    public var isConnectionError: Bool { code == "connection_error" || code == "timeout" }

    public var errorDescription: String? {
        let text = [title, detail].compactMap { $0 }.joined(separator: " ")
        let tail = [code, requestID.map { "request \($0)" }].compactMap { $0 }.joined(separator: ", ")
        return "\(text) [\(tail)]"
    }

    /// Builds an error from a problem+json body (or whatever came back).
    static func from(status: Int, data: Data, headers: [String: String], retryAfter: Double?) -> PrivatizeError {
        let p = try? JSONDecoder().decode(Problem.self, from: data)
        return PrivatizeError(
            status: status,
            code: p?.code ?? "http_\(status)",
            title: p?.title ?? "The API answered with HTTP \(status).",
            detail: p?.detail,
            requestID: p?.requestID ?? headers["privatize-request-id"],
            docURL: p?.type,
            param: p?.param,
            retryAfter: retryAfter,
            headers: headers
        )
    }

    static func local(_ code: String, _ title: String, param: String? = nil) -> PrivatizeError {
        PrivatizeError(code: code, title: title, param: param)
    }
}
