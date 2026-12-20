// Unit tests against a mock of the API (a URLProtocol). Run: swift test
import XCTest
import CryptoKit
@testable import Privatize

// MARK: - Mock

struct Recorded {
    var method: String
    var url: URL
    var headers: [String: String]
    var body: Data
    var path: String { url.path }
    var query: [String: String] {
        var out: [String: String] = [:]
        for item in URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? [] { out[item.name] = item.value ?? "" }
        return out
    }
}

enum Reply {
    case json(Int, Any, [String: String] = [:])
    case raw(Int, Data, [String: String])
    case drop
    case hang
}

final class Mock: @unchecked Sendable {
    static let shared = Mock()
    private let lock = NSLock()
    private var _log: [Recorded] = []
    private var _script: [String: [Reply]] = [:]
    var padTrap: String?

    var log: [Recorded] { lock.lock(); defer { lock.unlock() }; return _log }
    func reset() { lock.lock(); _log = []; _script = [:]; padTrap = nil; lock.unlock() }
    func clearLog() { lock.lock(); _log = []; lock.unlock() }
    func queue(_ path: String, _ replies: [Reply]) { lock.lock(); _script[path] = replies; lock.unlock() }
    func record(_ r: Recorded) -> (Int, Reply?) {
        lock.lock(); defer { lock.unlock() }
        _log.append(r)
        var next: Reply?
        if var list = _script[r.path], !list.isEmpty { next = list.removeFirst(); _script[r.path] = list }
        return (_log.count, next)
    }
}

let STAMP: [String: Any] = ["list_version": "2026-12-14", "updated_at": "2026-12-20T14:00:00Z", "sources": [["name": "Test"]]]
let LISTED: [String: [String]] = ["scam.example.com": ["scam"], "phish.example.org": ["phishing"]]
let COMPANIES: [[String: Any]] = ["a", "b", "c", "d", "e"].map {
    ["id": $0, "name": $0.uppercased(), "parent": NSNull(), "role": "ads", "role_label": "Ad network", "risk": "high", "rated": true, "url": "/v1/company/\($0)"]
}
func sha(_ s: String) -> String { SHA256.hash(data: Data(s.utf8)).map { String(format: "%02x", $0) }.joined() }
func problem(_ status: Int, _ code: String, _ extra: [String: Any] = [:]) -> [String: Any] {
    var p: [String: Any] = ["type": "https://developer.example/docs/errors#\(code)", "title": "Title for \(code).", "status": status,
                            "code": code, "detail": "Detail.", "request_id": "req_p\(status)"]
    for (k, v) in extra { p[k] = v }
    return p
}
func merged(_ a: [String: Any]) -> [String: Any] { a.merging(STAMP) { x, _ in x } }

final class MockProtocol: URLProtocol {
    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func stopLoading() {}

    override func startLoading() {
        var body = request.httpBody ?? Data()
        if body.isEmpty, let stream = request.httpBodyStream {
            stream.open(); defer { stream.close() }
            var buf = [UInt8](repeating: 0, count: 4096)
            while stream.hasBytesAvailable { let n = stream.read(&buf, maxLength: buf.count); if n <= 0 { break }; body.append(buf, count: n) }
        }
        let rec = Recorded(method: request.httpMethod ?? "GET", url: request.url!, headers: request.allHTTPHeaderFields ?? [:], body: body)
        let (n, queued) = Mock.shared.record(rec)
        let reply = queued ?? route(rec)
        switch reply {
        case .drop: client?.urlProtocol(self, didFailWithError: URLError(.networkConnectionLost))
        case .hang: break
        case .json(let status, let obj, let headers):
            respond(status, try! JSONSerialization.data(withJSONObject: obj), headers, n)
        case .raw(let status, let data, let headers): respond(status, data, headers, n)
        }
    }

    private func respond(_ status: Int, _ data: Data, _ extra: [String: String], _ n: Int) {
        var h = ["Content-Type": status >= 400 ? "application/problem+json" : "application/json", "Privatize-Request-Id": "req_\(n)",
                 "RateLimit-Limit": "100", "RateLimit-Remaining": "99", "RateLimit-Reset": "42"]
        for (k, v) in extra { h[k] = v }
        let res = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: "HTTP/1.1", headerFields: h)!
        client?.urlProtocol(self, didReceive: res, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: data)
        client?.urlProtocolDidFinishLoading(self)
    }

    private func route(_ r: Recorded) -> Reply {
        let p = r.path
        if p.hasPrefix("/v1/domain/") {
            let host = String(p.dropFirst(11))
            return .json(200, merged(["object": "domain", "host": host, "data_collector": true, "kind": "data_collector", "lists": ["data_collectors"],
                                      "match": ["list": "data_collectors", "name": host, "match": "exact"],
                                      "company": ["id": "meta", "name": "Meta", "parent": NSNull(), "role": "social", "role_label": "Social network",
                                                  "risk": "high", "rated": true, "url": "/v1/company/meta"]]))
        }
        if p == "/v1/domains" {
            let d = ((try? JSONSerialization.jsonObject(with: r.body)) as? [String: [String]])?["domains"] ?? []
            return .json(200, merged(["object": "list", "count": d.count, "counted": d.count, "data": d.map { ["host": $0, "kind": "unlisted"] }]))
        }
        if p.hasPrefix("/v1/check/range/") {
            let prefix = String(p.dropFirst(16))
            var matches: [[String: Any]] = LISTED.map { (sha($0.key), $0.value) }.filter { $0.0.hasPrefix(prefix) }
                .map { ["suffix": String($0.0.dropFirst(5)), "lists": $0.1] }
            matches.append(["suffix": String(repeating: "0", count: 59), "lists": [String]()]) // padding
            if let trap = Mock.shared.padTrap { matches.append(["suffix": String(sha(trap).dropFirst(5)), "lists": [String]()]) }
            return .json(200, merged(["object": "hash_range", "prefix": prefix, "hash": "sha256", "padded": true, "count": matches.count, "matches": matches]))
        }
        if p == "/v1/companies" {
            let q = r.query
            let limit = Int(q["limit"] ?? "") ?? 100
            let start = q["starting_after"].flatMap { a in COMPANIES.firstIndex { ($0["id"] as! String) == a }.map { $0 + 1 } } ?? 0
            let data = Array(COMPANIES[start..<min(COMPANIES.count, start + limit)])
            return .json(200, merged(["object": "list", "data": data, "has_more": start + limit < COMPANIES.count]))
        }
        if p == "/v1/check" {
            return .json(200, merged(["object": "link_check", "host": r.query["url"] ?? "", "verdict": "not_listed", "match": NSNull(), "note": "n"]))
        }
        return .json(404, problem(404, "not_found"))
    }
}

// MARK: - Tests

final class ClientTests: XCTestCase {
    var mock: Mock { Mock.shared }

    func client(maxRetries: Int = 2, timeout: TimeInterval = 30, initialRetryDelay: TimeInterval = 0.005) throws -> Privatize {
        mock.reset()
        let config = URLSessionConfiguration.ephemeral
        config.protocolClasses = [MockProtocol.self]
        return try Privatize(apiKey: "pvz_test_sk_unit", baseURL: URL(string: "http://mock.local")!, timeout: timeout, maxRetries: maxRetries,
                             session: URLSession(configuration: config), initialRetryDelay: initialRetryDelay)
    }

    func caught(_ body: () async throws -> Void) async -> PrivatizeError? {
        do { try await body(); return nil } catch let e as PrivatizeError { return e } catch { XCTFail("unexpected \(error)"); return nil }
    }

    func testSendsKeyUserAgentAndExposesRequestIDAndRateLimit() async throws {
        let c = try client()
        let d = try await c.lookupDomain("graph.facebook.com")
        XCTAssertEqual(d.company?.name, "Meta")
        XCTAssertEqual(d.company?.roleLabel, "Social network")
        XCTAssertEqual(d.listVersion, "2026-12-14")
        XCTAssertEqual(d.response?.requestID, "req_1")
        XCTAssertEqual(d.response?.rateLimit, RateLimit(limit: 100, remaining: 99, reset: 42))
        XCTAssertEqual(mock.log[0].headers["Authorization"], "Bearer pvz_test_sk_unit")
        XCTAssertEqual(mock.log[0].headers["User-Agent"], "privatize-swift/\(Privatize.version)")
        XCTAssertTrue(c.testMode)
    }

    func testNeedsAKey() {
        if ProcessInfo.processInfo.environment["PRIVATIZE_API_KEY"] != nil { return }
        XCTAssertThrowsError(try Privatize()) { XCTAssertTrue(($0 as? PrivatizeError)?.isInvalidKey == true) }
    }

    func testProblemBecomesPrivatizeErrorWithEveryField() async throws {
        let c = try client()
        mock.queue("/v1/domain/x.com", [.json(402, problem(402, "insufficient_credit"))])
        let e = await caught { _ = try await c.lookupDomain("x.com") }
        XCTAssertEqual(e?.status, 402)
        XCTAssertEqual(e?.code, "insufficient_credit")
        XCTAssertEqual(e?.title, "Title for insufficient_credit.")
        XCTAssertEqual(e?.detail, "Detail.")
        XCTAssertEqual(e?.requestID, "req_p402")
        XCTAssertEqual(e?.docURL, "https://developer.example/docs/errors#insufficient_credit")
        XCTAssertEqual(e?.isInsufficientCredit, true)
        XCTAssertEqual(e?.isRateLimited, false)
        XCTAssertEqual(mock.log.count, 1, "4xx other than 429 is never retried")
    }

    func testInvalidKeyIsNotRetried() async throws {
        let c = try client()
        mock.queue("/v1/domain/x.com", [.json(401, problem(401, "invalid_key"))])
        let e = await caught { _ = try await c.lookupDomain("x.com") }
        XCTAssertEqual(e?.isInvalidKey, true)
        XCTAssertEqual(mock.log.count, 1)
    }

    func testBodyThatIsNotJSONStillGivesAUsefulError() async throws {
        let c = try client(maxRetries: 0)
        mock.queue("/v1/domain/x.com", [.raw(502, Data("<html>".utf8), ["Content-Type": "text/html"])])
        let e = await caught { _ = try await c.lookupDomain("x.com") }
        XCTAssertEqual(e?.code, "http_502")
        XCTAssertEqual(e?.status, 502)
    }

    func testRetriesServerErrorsThenSucceeds() async throws {
        let c = try client(maxRetries: 4)
        mock.queue("/v1/domain/x.com", [500, 502, 503, 504].map { .json($0, problem($0, "internal_error")) })
        let d = try await c.lookupDomain("x.com")
        XCTAssertEqual(d.host, "x.com")
        XCTAssertEqual(mock.log.count, 5)
    }

    func testGivesUpAfterMaxRetries() async throws {
        let c = try client(maxRetries: 2)
        mock.queue("/v1/domain/x.com", Array(repeating: .json(503, problem(503, "unavailable")), count: 4))
        let e = await caught { _ = try await c.lookupDomain("x.com") }
        XCTAssertEqual(e?.status, 503)
        XCTAssertEqual(mock.log.count, 3)
    }

    func testRateLimitHonoursRetryAfterInBodyAndHeader() async throws {
        let c = try client(initialRetryDelay: 0.001)
        mock.queue("/v1/domain/x.com", [.json(429, problem(429, "rate_limited", ["retry_after": 0.3])),
                                        .json(429, problem(429, "rate_limited"), ["Retry-After": "1"])])
        let t0 = Date()
        _ = try await c.lookupDomain("x.com")
        let waited = Date().timeIntervalSince(t0)
        XCTAssertEqual(mock.log.count, 3)
        XCTAssertGreaterThanOrEqual(waited, 1.25, "waited \(waited) s, expected at least 1.3 s")
    }

    func testRateLimitThatOutlastsRetriesKeepsRetryAfter() async throws {
        let c = try client(maxRetries: 0)
        mock.queue("/v1/domain/x.com", [.json(429, problem(429, "rate_limited", ["retry_after": 60]))])
        let e = await caught { _ = try await c.lookupDomain("x.com") }
        XCTAssertEqual(e?.isRateLimited, true)
        XCTAssertEqual(e?.retryAfter, 60)
    }

    func testNetworkErrorsAreRetried() async throws {
        let c = try client()
        mock.queue("/v1/domain/x.com", [.drop, .drop])
        let d = try await c.lookupDomain("x.com")
        XCTAssertEqual(d.host, "x.com")
        XCTAssertEqual(mock.log.count, 3)
    }

    func testNetworkErrorsThatPersistBecomeConnectionErrors() async throws {
        let c = try client(maxRetries: 1)
        mock.queue("/v1/domain/x.com", [.drop, .drop])
        let e = await caught { _ = try await c.lookupDomain("x.com") }
        XCTAssertEqual(e?.code, "connection_error")
        XCTAssertNil(e?.status)
        XCTAssertEqual(e?.isConnectionError, true)
    }

    func testIdempotencyKeyIsSentAndReusedOnEveryRetry() async throws {
        let c = try client()
        mock.queue("/v1/domains", [.json(500, problem(500, "internal_error")), .drop])
        let r = try await c.lookupDomains(["a.com", "b.com"])
        XCTAssertEqual(r.count, 2)
        XCTAssertEqual(mock.log.count, 3)
        let keys = mock.log.map { $0.headers["Idempotency-Key"] ?? "" }
        XCTAssertGreaterThanOrEqual(keys[0].count, 16)
        XCTAssertEqual(Set(keys).count, 1, "same key on every attempt")
        let body = try JSONSerialization.jsonObject(with: mock.log[0].body) as? [String: [String]]
        XCTAssertEqual(body?["domains"], ["a.com", "b.com"])
        _ = try await c.lookupDomains(["a.com"], idempotencyKey: "mine-1")
        XCTAssertEqual(mock.log.last?.headers["Idempotency-Key"], "mine-1")
    }

    func testBatchSizeIsCheckedBeforeSending() async throws {
        let c = try client()
        let empty = await caught { _ = try await c.lookupDomains([]) }
        XCTAssertEqual(empty?.code, "missing_domains")
        let big = await caught { _ = try await c.lookupDomains(Array(repeating: "a.com", count: 1001)) }
        XCTAssertEqual(big?.code, "too_many_domains")
        XCTAssertNil(big?.status)
        XCTAssertEqual(mock.log.count, 0)
    }

    func testPrivateCheckFindsListedParentAndSendsOnlyPrefixes() async throws {
        let c = try client()
        let r = try await c.checkLinkPrivately("https://login.a.scam.example.com/pay?x=1")
        XCTAssertEqual(r.host, "login.a.scam.example.com")
        XCTAssertEqual(r.verdict, "listed")
        XCTAssertEqual(r.match, LinkMatch(name: "scam.example.com", match: "domain", lists: ["scam"]))
        XCTAssertEqual(r.object, "link_check")
        XCTAssertEqual(r.isPrivate, true)
        XCTAssertEqual(r.listVersion, "2026-12-14")
        XCTAssertNotNil(r.response?.requestID)
        for l in mock.log {
            XCTAssertNotNil(l.path.range(of: "^/v1/check/range/[0-9a-f]{5}$", options: .regularExpression))
            XCTAssertEqual(l.headers["Privatize-Padding"], "true")
            XCTAssertFalse(l.url.absoluteString.contains("example.com"), "the link never leaves this device")
            XCTAssertFalse(l.headers.values.contains { $0.contains("example.com") })
        }
        XCTAssertEqual(mock.log.count, 3, "stops at the first (most specific) listed name")
    }

    func testPrivateCheckExactNotListedAndPaddingNeverMatches() async throws {
        let c = try client()
        let exact = try await c.checkLinkPrivately("phish.example.org")
        XCTAssertEqual(exact.match, LinkMatch(name: "phish.example.org", match: "exact", lists: ["phishing"]))
        mock.clearLog()
        mock.padTrap = "clean.example.net"
        let clean = try await c.checkLinkPrivately("https://clean.example.net/")
        XCTAssertEqual(clean.verdict, "not_listed")
        XCTAssertNil(clean.match)
        XCTAssertEqual(mock.log.count, 2)
        let bad = await caught { _ = try await c.checkLinkPrivately("not a link") }
        XCTAssertEqual(bad?.code, "invalid_url")
    }

    func testListCompaniesOnePageOrEveryCompany() async throws {
        let c = try client()
        let page = try await c.listCompanies(role: "ads", limit: 2)
        XCTAssertEqual(page.data.map(\.id), ["a", "b"])
        XCTAssertTrue(page.hasMore)
        XCTAssertEqual(mock.log[0].query["role"], "ads")
        mock.clearLog()
        var ids: [String] = []
        for try await company in c.companies(limit: 2) { ids.append(company.id ?? "") }
        XCTAssertEqual(ids, ["a", "b", "c", "d", "e"])
        XCTAssertEqual(mock.log.map { $0.query["starting_after"] ?? "-" }, ["-", "b", "d"])
    }

    func testCheckLinkSendsTheLinkAsAQueryParameter() async throws {
        let c = try client()
        let r = try await c.checkLink("https://example.com/a b+c")
        XCTAssertEqual(r.verdict, "not_listed")
        XCTAssertEqual(mock.log[0].query["url"], "https://example.com/a b+c")
    }
}

// MARK: - Host names: parity with lists/lib/lookup.mjs

final class LinkCandidateTests: XCTestCase {
    func testParityWithReference() throws {
        let file = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .appendingPathComponent("../../../tools/fixtures/parity-mini.json").standardizedFileURL
        guard let data = try? Data(contentsOf: file) else { throw XCTSkip("tools/fixtures not here") }
        let cases = try JSONSerialization.jsonObject(with: data) as! [[String: Any]]
        XCTAssertGreaterThan(cases.count, 40)
        for c in cases {
            let input = c["input"] as! String
            XCTAssertEqual(HostNames.linkCandidates(input), c["candidates"] as! [String], "input \(input)")
        }
    }

    func testPunycode() {
        XCTAssertEqual(HostNames.normalize("bücher.de"), "xn--bcher-kva.de")
        XCTAssertEqual(HostNames.normalize("https://münchen.de/x"), "xn--mnchen-3ya.de")
        XCTAssertEqual(Punycode.encode("例え"), "r8jz45g")
    }
}
