// Integration test against a running API (the local dev server by default). Uses the public demo key: 10 requests a
// minute, so this file makes 6 counted calls. Run: PRIVATIZE_INTEGRATION=1 swift test --filter IntegrationTests
import XCTest
@testable import Privatize

final class IntegrationTests: XCTestCase {
    static let demoKey = "pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01"
    static let listedLink = "https://1-apple.com.tw/login" // on the scam feed in the local data
    let env = ProcessInfo.processInfo.environment
    var baseURL: URL { URL(string: env["PRIVATIZE_API_BASE"] ?? "http://localhost:8917")! }

    func client(key: String? = nil, maxRetries: Int = 2) throws -> Privatize {
        guard env["PRIVATIZE_INTEGRATION"] == "1" else { throw XCTSkip("set PRIVATIZE_INTEGRATION=1") }
        return try Privatize(apiKey: key ?? env["PRIVATIZE_API_KEY"] ?? Self.demoKey, baseURL: baseURL, maxRetries: maxRetries)
    }

    func testLookupDomainNamesMeta() async throws {
        let c = try client()
        let d = try await c.lookupDomain("graph.facebook.com")
        XCTAssertEqual(d.company?.name, "Meta")
        XCTAssertEqual(d.company?.roleLabel, "Social network")
        XCTAssertFalse(d.listVersion.isEmpty)
        XCTAssertFalse(d.updatedAt.isEmpty)
        XCTAssertTrue(d.response?.requestID?.hasPrefix("req_") == true)
        XCTAssertNotNil(d.response?.rateLimit?.limit)
    }

    func testGetCompanyAndListCompanies() async throws {
        let c = try client()
        let meta = try await c.getCompany("meta")
        XCTAssertEqual(meta.object, "company")
        XCTAssertTrue(meta.domains.contains("graph.facebook.com"))
        let page = try await c.listCompanies(limit: 2)
        XCTAssertEqual(page.data.count, 2)
    }

    func testPrivateCheckMatchesPlainCheck() async throws {
        let c = try client()
        let plain = try await c.checkLink(Self.listedLink)
        let priv = try await c.checkLinkPrivately(Self.listedLink)
        XCTAssertEqual(plain.verdict, "listed")
        XCTAssertEqual(priv.host, plain.host)
        XCTAssertEqual(priv.verdict, plain.verdict)
        XCTAssertEqual(priv.match, plain.match)
        XCTAssertEqual(priv.listVersion, plain.listVersion)
    }

    func testErrorsComeBackAsPrivatizeError() async throws {
        let bad = try client(key: "pvz_live_sk_not_a_real_key", maxRetries: 0)
        do {
            _ = try await bad.lookupDomain("example.org")
            XCTFail("expected an error")
        } catch let e as PrivatizeError {
            XCTAssertTrue(e.isInvalidKey)
            XCTAssertTrue(e.requestID?.hasPrefix("req_") == true)
            XCTAssertTrue(e.docURL?.hasSuffix("errors#invalid_key") == true)
        }
        do {
            _ = try await client().lookupDomains(["example.org"])
        } catch let e as PrivatizeError {
            XCTAssertEqual(e.status, 403, "the demo key can't batch")
        }
    }
}
