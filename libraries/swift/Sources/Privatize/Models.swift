// Answers from the Privatize API. They follow openapi/openapi.json (components.schemas).
// MIT License. Copyright 2026 The Okay Company.
import Foundation

/// Where a list or map came from, and under which licence.
public struct Source: Codable, Hashable, Sendable {
    public var name: String?
    public var url: String?
    public var license: String?
    public var usedFor: [String]?
    public var list: String?

    enum CodingKeys: String, CodingKey { case name, url, license, usedFor = "used_for", list }
}

/// The RateLimit-Limit, RateLimit-Remaining and RateLimit-Reset headers (reset is in seconds).
public struct RateLimit: Hashable, Sendable {
    public var limit: Int?
    public var remaining: Int?
    public var reset: Int?
}

/// What came with an answer besides the data.
public struct ResponseInfo: Hashable, Sendable {
    public var statusCode: Int
    /// Privatize-Request-Id: quote it when you write to us.
    public var requestID: String?
    public var rateLimit: RateLimit?
    public var headers: [String: String]
}

/// Every answer carries the response it came with.
public protocol PrivatizeResponse: Decodable, Sendable {
    var response: ResponseInfo? { get set }
}

public struct CompanySummary: Codable, Hashable, Sendable {
    /// nil when no company in the map matches and the name is only the registered domain.
    public var id: String?
    public var name: String
    public var parent: String?
    /// social, ads, exchange, broker, location, attribution, analytics, replay, messaging, measurement, crash, apple,
    /// applelocation, scam, service or other.
    public var role: String
    public var roleLabel: String
    /// "high", "medium", "low" or nil: Privatize's rating of this kind of service, not a finding about the company.
    public var risk: String?
    public var rated: Bool
    public var url: String?

    enum CodingKeys: String, CodingKey { case id, name, parent, role, roleLabel = "role_label", risk, rated, url }
}

/// Which list named the address, and whether the name matched exactly or as a parent domain.
public struct ListMatch: Codable, Hashable, Sendable {
    public var list: String
    public var name: String
    /// "exact" or "domain".
    public var match: String
}

public struct CompanyMatch: Codable, Hashable, Sendable {
    public var name: String
    public var match: String
}

/// GET /v1/domain/{host}: which company is behind an address, and which lists name it.
public struct Domain: PrivatizeResponse, Codable, Hashable {
    public var object: String
    public var host: String
    public var dataCollector: Bool
    /// data_collector, scam, adult, gambling, service, unlisted or protected.
    public var kind: String
    /// Any of data_collectors, scam, adult, gambling.
    public var lists: [String]
    public var match: ListMatch?
    public var company: CompanySummary?
    public var companyMatch: CompanyMatch?
    public var listVersion: String
    public var updatedAt: String
    public var sources: [Source]
    public var response: ResponseInfo?

    enum CodingKeys: String, CodingKey {
        case object, host, dataCollector = "data_collector", kind, lists, match, company, companyMatch = "company_match"
        case listVersion = "list_version", updatedAt = "updated_at", sources
    }
}

/// One answer inside a DomainList: a lookup, or `error == "invalid_host"` for a name that isn't a hostname.
public struct DomainListItem: Codable, Hashable, Sendable {
    public var host: String
    public var error: String?
    public var dataCollector: Bool?
    public var kind: String?
    public var lists: [String]?
    public var match: ListMatch?
    public var company: CompanySummary?
    public var companyMatch: CompanyMatch?

    enum CodingKeys: String, CodingKey {
        case host, error, dataCollector = "data_collector", kind, lists, match, company, companyMatch = "company_match"
    }
}

/// POST /v1/domains.
public struct DomainList: PrivatizeResponse, Codable, Hashable {
    public var object: String
    public var count: Int
    /// How many lookups this request was charged (0 on an idempotent replay).
    public var counted: Int
    public var data: [DomainListItem]
    public var listVersion: String
    public var updatedAt: String
    public var sources: [Source]
    public var response: ResponseInfo?

    enum CodingKeys: String, CodingKey {
        case object, count, counted, data, listVersion = "list_version", updatedAt = "updated_at", sources
    }
}

/// GET /v1/company/{id}: a company's profile.
public struct Company: PrivatizeResponse, Codable, Hashable {
    public var object: String
    public var id: String
    public var name: String
    public var parent: String?
    public var dataCollector: Bool
    public var role: String
    public var roleLabel: String
    public var risk: String?
    public var rated: Bool?
    public var does: String
    public var typicallyCollects: [String]
    public var domains: [String]
    public var sdks: [String]
    public var listVersion: String
    public var updatedAt: String
    public var sources: [Source]
    public var response: ResponseInfo?

    enum CodingKeys: String, CodingKey {
        case object, id, name, parent, dataCollector = "data_collector", role, roleLabel = "role_label", risk, rated, does
        case typicallyCollects = "typically_collects", domains, sdks, listVersion = "list_version", updatedAt = "updated_at", sources
    }
}

/// GET /v1/companies: one page.
public struct CompanyList: PrivatizeResponse, Codable, Hashable {
    public var object: String
    public var data: [CompanySummary]
    public var hasMore: Bool
    public var listVersion: String
    public var updatedAt: String
    public var sources: [Source]
    public var response: ResponseInfo?

    enum CodingKeys: String, CodingKey {
        case object, data, hasMore = "has_more", listVersion = "list_version", updatedAt = "updated_at", sources
    }
}

public struct LinkMatch: Codable, Hashable, Sendable {
    public var name: String
    /// "exact" or "domain".
    public var match: String
    public var lists: [String]
}

/// GET /v1/check, and checkLinkPrivately (same shape, `isPrivate == true`).
public struct LinkCheck: PrivatizeResponse, Codable, Hashable {
    public var object: String
    public var host: String
    /// "listed" or "not_listed".
    public var verdict: String
    public var match: LinkMatch?
    public var note: String
    /// true when the answer came from checkLinkPrivately.
    public var isPrivate: Bool?
    public var listVersion: String
    public var updatedAt: String
    public var sources: [Source]
    public var response: ResponseInfo?

    public var isListed: Bool { verdict == "listed" }

    enum CodingKeys: String, CodingKey {
        case object, host, verdict, match, note, isPrivate = "private", listVersion = "list_version", updatedAt = "updated_at", sources
    }
}

/// GET /v1/check/range/{prefix}.
public struct HashRange: PrivatizeResponse, Codable, Hashable {
    public struct Entry: Codable, Hashable, Sendable {
        /// The other 59 hex characters.
        public var suffix: String
        /// Empty for padding.
        public var lists: [String]
    }
    public var object: String
    public var prefix: String
    public var hash: String?
    public var padded: Bool?
    public var count: Int?
    public var matches: [Entry]
    public var listVersion: String
    public var updatedAt: String
    public var sources: [Source]
    public var response: ResponseInfo?

    enum CodingKeys: String, CodingKey {
        case object, prefix, hash, padded, count, matches, listVersion = "list_version", updatedAt = "updated_at", sources
    }
}

/// RFC 9457 problem details, as the API sends them.
public struct Problem: Codable, Hashable, Sendable {
    public var type: String?
    public var title: String?
    public var status: Int?
    public var code: String?
    public var detail: String?
    public var requestID: String?
    public var param: String?
    public var retryAfter: Double?

    enum CodingKeys: String, CodingKey {
        case type, title, status, code, detail, requestID = "request_id", param, retryAfter = "retry_after"
    }
}

/// GET /v1/lists/version.
public struct ListsVersion: PrivatizeResponse, Codable, Hashable {
    public struct LinkFeed: Codable, Hashable, Sendable {
        public var version: String
        public var updatedAt: String
        enum CodingKeys: String, CodingKey { case version, updatedAt = "updated_at" }
    }
    public var listVersion: String
    public var mapVersion: String?
    public var updatedAt: String
    public var sources: [Source]
    public var linkFeed: LinkFeed?
    public var snapshot: String?
    public var response: ResponseInfo?

    enum CodingKeys: String, CodingKey {
        case listVersion = "list_version", mapVersion = "map_version", updatedAt = "updated_at", sources, linkFeed = "link_feed", snapshot
    }
}

/// A tracking SDK, with its package names per ecosystem (npm, cocoapods, swiftpm, gradle, pypi, …).
public struct SdkEntry: Decodable, Hashable, Sendable {
    public var id: String
    public var company: String?
    public var name: String
    public var packages: [String: [String]]

    private struct Key: CodingKey {
        var stringValue: String
        var intValue: Int? { nil }
        init(stringValue: String) { self.stringValue = stringValue }
        init?(intValue: Int) { nil }
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: Key.self)
        id = try c.decode(String.self, forKey: Key(stringValue: "id"))
        name = try c.decode(String.self, forKey: Key(stringValue: "name"))
        company = try c.decodeIfPresent(String.self, forKey: Key(stringValue: "company"))
        var packages: [String: [String]] = [:]
        for key in c.allKeys where !["id", "name", "company"].contains(key.stringValue) {
            if let list = try? c.decode([String].self, forKey: key) { packages[key.stringValue] = list }
        }
        self.packages = packages
    }
}

/// GET /v1/sdks: tracking SDKs by package name, with hints for Apple's privacy label and Google's Data safety form.
public struct Sdks: PrivatizeResponse, Decodable, Hashable {
    public var listVersion: String
    public var mapVersion: String?
    public var updatedAt: String?
    public var sources: [Source]
    public var license: String?
    public var hintsByRole: [String: JSONValue]
    public var sdks: [SdkEntry]
    public var response: ResponseInfo?

    enum CodingKeys: String, CodingKey {
        case listVersion = "list_version", mapVersion = "map_version", updatedAt = "updated_at", sources, license
        case hintsByRole = "hints_by_role", sdks
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        listVersion = try c.decode(String.self, forKey: .listVersion)
        mapVersion = try c.decodeIfPresent(String.self, forKey: .mapVersion)
        updatedAt = try c.decodeIfPresent(String.self, forKey: .updatedAt)
        sources = try c.decodeIfPresent([Source].self, forKey: .sources) ?? []
        license = try c.decodeIfPresent(String.self, forKey: .license)
        hintsByRole = try c.decodeIfPresent([String: JSONValue].self, forKey: .hintsByRole) ?? [:]
        sdks = try c.decodeIfPresent([SdkEntry].self, forKey: .sdks) ?? []
    }
}

/// Any JSON value, for the parts of an answer without a fixed shape.
public enum JSONValue: Codable, Hashable, Sendable {
    case null
    case bool(Bool)
    case number(Double)
    case string(String)
    case array([JSONValue])
    case object([String: JSONValue])

    public init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() { self = .null }
        else if let b = try? c.decode(Bool.self) { self = .bool(b) }
        else if let n = try? c.decode(Double.self) { self = .number(n) }
        else if let s = try? c.decode(String.self) { self = .string(s) }
        else if let a = try? c.decode([JSONValue].self) { self = .array(a) }
        else { self = .object(try c.decode([String: JSONValue].self)) }
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .null: try c.encodeNil()
        case .bool(let b): try c.encode(b)
        case .number(let n): try c.encode(n)
        case .string(let s): try c.encode(s)
        case .array(let a): try c.encode(a)
        case .object(let o): try c.encode(o)
        }
    }

    public subscript(key: String) -> JSONValue? { if case .object(let o) = self { return o[key] } else { return nil } }
    public var stringValue: String? { if case .string(let s) = self { return s } else { return nil } }
}
