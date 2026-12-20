// Privatize API client for Swift. Name the companies your house talks to.
// Foundation and CryptoKit only. MIT License. Copyright 2026 The Okay Company.
import Foundation
import CryptoKit

public final class Privatize: Sendable {
    public static let version = "0.1.0"
    public static let maxBatch = 1000

    public let baseURL: URL
    public let timeout: TimeInterval
    public let maxRetries: Int
    public let initialRetryDelay: TimeInterval
    public let maxRetryDelay: TimeInterval
    public let maxRetryAfter: TimeInterval
    private let apiKey: String
    private let session: URLSession

    static let retryStatus: Set<Int> = [429, 500, 502, 503, 504]
    static let noteListed = "On a public scam, phishing or malware list. Lists can be wrong."
    static let noteNotListed = "Not on our lists. That doesn't prove it's safe."

    /// Without a key, PRIVATIZE_API_KEY is used; without a base URL, PRIVATIZE_API_BASE, then the production API.
    public init(apiKey: String? = nil, baseURL: URL? = nil, timeout: TimeInterval = 30, maxRetries: Int = 2,
                session: URLSession = .shared, initialRetryDelay: TimeInterval = 0.5, maxRetryDelay: TimeInterval = 8,
                maxRetryAfter: TimeInterval = 60) throws {
        let env = ProcessInfo.processInfo.environment
        guard let key = apiKey ?? env["PRIVATIZE_API_KEY"], !key.isEmpty else {
            throw PrivatizeError(code: "missing_key", title: "No API key.",
                                 detail: "Pass one to Privatize(apiKey:) or set PRIVATIZE_API_KEY. Get a free key, or try the demo key, at \(PrivatizeHosts.docsURL.absoluteString).")
        }
        self.apiKey = key
        let base = baseURL ?? env["PRIVATIZE_API_BASE"].flatMap { URL(string: $0) } ?? PrivatizeHosts.defaultBaseURL
        var text = base.absoluteString
        while text.hasSuffix("/") { text.removeLast() }
        self.baseURL = URL(string: text) ?? base
        self.timeout = timeout
        self.maxRetries = maxRetries
        self.session = session
        self.initialRetryDelay = initialRetryDelay
        self.maxRetryDelay = maxRetryDelay
        self.maxRetryAfter = maxRetryAfter
    }

    /// True for pvz_test_ keys: fixed fixture answers, never billed.
    public var testMode: Bool { apiKey.hasPrefix("pvz_test_") }

    // MARK: - Lookups

    /// Which company is behind an address, and which lists name it.
    public func lookupDomain(_ host: String) async throws -> Domain {
        let h = host.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !h.isEmpty else { throw PrivatizeError.local("invalid_host", "That isn't a domain or hostname.", param: "host") }
        return try await send("GET", path: "/v1/domain/" + Self.encode(h))
    }

    /// Up to 1,000 addresses in one request. Safe to retry: an Idempotency-Key is sent (and reused on retries).
    public func lookupDomains(_ hosts: [String], idempotencyKey: String? = nil) async throws -> DomainList {
        guard !hosts.isEmpty else { throw PrivatizeError.local("missing_domains", "Send at least one domain.", param: "domains") }
        guard hosts.count <= Self.maxBatch else {
            throw PrivatizeError.local("too_many_domains", "At most \(Self.maxBatch) domains a request.", param: "domains")
        }
        let body = try JSONEncoder().encode(["domains": hosts])
        return try await send("POST", path: "/v1/domains", body: body, idempotencyKey: idempotencyKey ?? UUID().uuidString.lowercased())
    }

    // MARK: - Link checks

    /// Checks a link against public scam, phishing and malware lists. We see the link; for privacy use checkLinkPrivately.
    public func checkLink(_ url: String) async throws -> LinkCheck {
        guard !url.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
            throw PrivatizeError.local("missing_url", "Add the link to check.", param: "url")
        }
        return try await send("GET", path: "/v1/check", query: [("url", url)])
    }

    /// The same answer as checkLink, but we can't see what you check. The link's host and each parent domain are hashed
    /// here (SHA-256); only the first 5 hex characters of a hash are sent, with padding, and the answers are compared here.
    public func checkLinkPrivately(_ url: String) async throws -> LinkCheck {
        let candidates = HostNames.linkCandidates(url)
        guard let host = candidates.first else { throw PrivatizeError.local("invalid_url", "That isn't a link we can check.", param: "url") }
        var ranges: [String: HashRange] = [:]
        var last: HashRange?
        var match: LinkMatch?
        for name in candidates {
            let hash = Self.sha256hex(name)
            let prefix = String(hash.prefix(5)), suffix = String(hash.dropFirst(5))
            if ranges[prefix] == nil {
                let range: HashRange = try await send("GET", path: "/v1/check/range/" + prefix, headers: ["Privatize-Padding": "true"])
                ranges[prefix] = range
                last = range
            }
            if let hit = ranges[prefix]?.matches.first(where: { $0.suffix == suffix && !$0.lists.isEmpty }) {
                match = LinkMatch(name: name, match: name == host ? "exact" : "domain", lists: hit.lists)
                break
            }
        }
        guard let stamp = last else { throw PrivatizeError.local("invalid_url", "That isn't a link we can check.", param: "url") }
        return LinkCheck(object: "link_check", host: host, verdict: match == nil ? "not_listed" : "listed", match: match,
                         note: match == nil ? Self.noteNotListed : Self.noteListed, isPrivate: true,
                         listVersion: stamp.listVersion, updatedAt: stamp.updatedAt, sources: stamp.sources, response: stamp.response)
    }

    // MARK: - Companies

    /// A company's profile: what it does, what it typically collects, its domains and SDKs.
    public func getCompany(_ id: String) async throws -> Company {
        guard !id.isEmpty else { throw PrivatizeError.local("invalid_id", "Pass a company id, like \"meta\".", param: "id") }
        return try await send("GET", path: "/v1/company/" + Self.encode(id))
    }

    /// One page of companies.
    public func listCompanies(q: String? = nil, role: String? = nil, limit: Int? = nil, startingAfter: String? = nil) async throws -> CompanyList {
        try await send("GET", path: "/v1/companies",
                       query: [("q", q), ("role", role), ("limit", limit.map(String.init)), ("starting_after", startingAfter)])
    }

    /// Every company, page after page: `for try await company in client.companies(role: "ads") { … }`.
    public func companies(q: String? = nil, role: String? = nil, limit: Int? = nil) -> AsyncThrowingStream<CompanySummary, Error> {
        AsyncThrowingStream { continuation in
            let task = Task {
                do {
                    var after: String?
                    while true {
                        let page = try await self.listCompanies(q: q, role: role, limit: limit, startingAfter: after)
                        for company in page.data { continuation.yield(company) }
                        guard page.hasMore, let lastID = page.data.last?.id else { break }
                        after = lastID
                    }
                    continuation.finish()
                } catch {
                    continuation.finish(throwing: error)
                }
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }

    // MARK: - Reference data

    /// Tracking SDKs by package name per ecosystem, with hints for Apple's privacy label and Google's Data safety form.
    public func sdks() async throws -> Sdks { try await send("GET", path: "/v1/sdks") }

    /// The versions of the weekly lists, the company map and the hourly link feed.
    public func listsVersion() async throws -> ListsVersion { try await send("GET", path: "/v1/lists/version") }

    /// The offline snapshot as gzip bytes (format: see the README).
    public func downloadSnapshot() async throws -> Data {
        try await perform("GET", path: "/v1/snapshot", query: [], body: nil, headers: ["Accept": "application/gzip"], idempotencyKey: nil).0
    }

    // MARK: - Transport

    func send<T: PrivatizeResponse>(_ method: String, path: String, query: [(String, String?)] = [], body: Data? = nil,
                                    headers: [String: String] = [:], idempotencyKey: String? = nil) async throws -> T {
        let (data, info) = try await perform(method, path: path, query: query, body: body, headers: headers, idempotencyKey: idempotencyKey)
        do {
            var value = try JSONDecoder().decode(T.self, from: data)
            value.response = info
            return value
        } catch {
            throw PrivatizeError(status: info.statusCode, code: "invalid_response", title: "The API's answer couldn't be read.",
                                 detail: String(describing: error), requestID: info.requestID, headers: info.headers)
        }
    }

    private func perform(_ method: String, path: String, query: [(String, String?)], body: Data?, headers: [String: String],
                         idempotencyKey: String?) async throws -> (Data, ResponseInfo) {
        var request = URLRequest(url: buildURL(path: path, query: query), timeoutInterval: timeout)
        request.httpMethod = method
        request.setValue("Bearer \(apiKey)", forHTTPHeaderField: "Authorization")
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        request.setValue("privatize-swift/\(Self.version)", forHTTPHeaderField: "User-Agent")
        for (k, v) in headers { request.setValue(v, forHTTPHeaderField: k) }
        if let body {
            request.httpBody = body
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        if let idempotencyKey { request.setValue(idempotencyKey, forHTTPHeaderField: "Idempotency-Key") } // the same on every retry

        var attempt = 0
        while true {
            let canRetry = attempt < maxRetries
            let data: Data, response: URLResponse
            do {
                (data, response) = try await session.data(for: request)
            } catch let error as URLError where error.code != .cancelled {
                if canRetry { try await sleep(backoff(attempt)); attempt += 1; continue }
                let timedOut = error.code == .timedOut
                throw PrivatizeError(code: timedOut ? "timeout" : "connection_error",
                                     title: timedOut ? "The request timed out." : "Couldn't reach the Privatize API.",
                                     detail: timedOut ? "No answer within \(Int(timeout)) seconds." : error.localizedDescription)
            }
            guard let http = response as? HTTPURLResponse else {
                throw PrivatizeError(code: "connection_error", title: "Couldn't reach the Privatize API.", detail: "The answer wasn't HTTP.")
            }
            let headerMap = Self.headerMap(http)
            if (200..<300).contains(http.statusCode) {
                return (data, ResponseInfo(statusCode: http.statusCode, requestID: headerMap["privatize-request-id"],
                                           rateLimit: Self.rateLimit(headerMap), headers: headerMap))
            }
            let wait = Self.retryAfter(headerMap, data)
            if Self.retryStatus.contains(http.statusCode), canRetry, (wait ?? 0) <= maxRetryAfter {
                try await sleep(wait ?? backoff(attempt))
                attempt += 1
                continue
            }
            throw PrivatizeError.from(status: http.statusCode, data: data, headers: headerMap, retryAfter: wait)
        }
    }

    private func backoff(_ attempt: Int) -> TimeInterval {
        let base = min(maxRetryDelay, initialRetryDelay * pow(2, Double(attempt)))
        return base * Double.random(in: 0.5...1) // jitter, so many clients don't retry in step
    }

    private func sleep(_ seconds: TimeInterval) async throws {
        if seconds > 0 { try await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000)) }
    }

    private func buildURL(path: String, query: [(String, String?)]) -> URL {
        var text = baseURL.absoluteString + path
        let pairs = query.compactMap { k, v in v.flatMap { $0.isEmpty ? nil : "\(Self.encode(k))=\(Self.encode($0))" } }
        if !pairs.isEmpty { text += "?" + pairs.joined(separator: "&") }
        return URL(string: text)!
    }

    // MARK: - Helpers

    private static let unreserved = CharacterSet(charactersIn: "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~")

    static func encode(_ s: String) -> String { s.addingPercentEncoding(withAllowedCharacters: unreserved) ?? s }

    static func sha256hex(_ s: String) -> String {
        SHA256.hash(data: Data(s.utf8)).map { String(format: "%02x", $0) }.joined()
    }

    static func headerMap(_ http: HTTPURLResponse) -> [String: String] {
        var out: [String: String] = [:]
        for (k, v) in http.allHeaderFields { out[String(describing: k).lowercased()] = String(describing: v) }
        return out
    }

    static func rateLimit(_ h: [String: String]) -> RateLimit? {
        let rl = RateLimit(limit: h["ratelimit-limit"].flatMap { Int($0) }, remaining: h["ratelimit-remaining"].flatMap { Int($0) },
                           reset: h["ratelimit-reset"].flatMap { Int($0) })
        return rl.limit == nil && rl.remaining == nil && rl.reset == nil ? nil : rl
    }

    /// Seconds to wait: the Retry-After header (seconds or an HTTP date), else retry_after in the problem body.
    static func retryAfter(_ h: [String: String], _ body: Data) -> TimeInterval? {
        if let value = h["retry-after"]?.trimmingCharacters(in: .whitespaces) {
            if let s = Double(value) { return max(0, s) }
            let f = DateFormatter()
            f.locale = Locale(identifier: "en_US_POSIX")
            f.timeZone = TimeZone(identifier: "GMT")
            f.dateFormat = "EEE, dd MMM yyyy HH:mm:ss zzz"
            if let date = f.date(from: value) { return max(0, date.timeIntervalSinceNow) }
        }
        if let p = try? JSONDecoder().decode(Problem.self, from: body), let s = p.retryAfter { return max(0, s) }
        return nil
    }
}
