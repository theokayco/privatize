# Privatize for Swift

Name the companies your house talks to. A small Swift client for the Privatize API: which company is behind an
address, whether a link is on a scam list (with a private check where we can't see what you check), and company
profiles. Typed answers, async/await, retries and clear errors. iOS 15+, macOS 12+, tvOS 15+, watchOS 8+.

## Install

Not published yet: Swift Package Index and a tagged release are coming soon. For now, add it from a local folder:

```swift
// Package.swift
dependencies: [
    .package(path: "../privatize/libraries/swift"),
],
targets: [
    .target(name: "MyApp", dependencies: [.product(name: "Privatize", package: "Privatize")]),
]
```

In Xcode: File > Add Package Dependencies > Add Local, and pick `libraries/swift`.

## 60-second quickstart

The demo key works without signing up (10 requests a minute, real data):

```swift
import Privatize

let privatize = try Privatize(apiKey: "pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01")
let domain = try await privatize.lookupDomain("graph.facebook.com")
print("\(domain.company?.name ?? "Unknown") · \(domain.company?.roleLabel ?? "")")
// Meta · Social network
```

Get your own free key (100,000 lookups and 10,000 link checks a month, no card) from the developer dashboard.
Without `apiKey:`, the client reads `PRIVATIZE_API_KEY`; without `baseURL:`, it reads `PRIVATIZE_API_BASE`, then uses
`PrivatizeHosts.defaultBaseURL`.

```swift
let privatize = try Privatize(
    apiKey: nil,                 // PRIVATIZE_API_KEY
    baseURL: nil,                // PRIVATIZE_API_BASE, then the production API
    timeout: 30,                 // seconds per attempt
    maxRetries: 2                // after the first try
)
```

Keep secret keys (`pvz_live_sk_…`) on your server. In an app, use a publishable key (`pvz_live_pk_…`) or the free
offline snapshot.

## Every method

Field names are camelCase in Swift; each maps to the API's snake_case name (`roleLabel` is `role_label`).

### lookupDomain(_:)

```swift
let d = try await privatize.lookupDomain("graph.facebook.com")
d.dataCollector        // true
d.kind                 // "data_collector"
d.company?.name        // "Meta"
d.company?.risk        // "high" (Privatize's rating of this kind of service, not a finding about the company)
d.listVersion          // "2026-12-14"
d.response?.requestID  // "req_2XYbARZywbOvu8vE"
```

The answer (as JSON):

```json
{
  "object": "domain",
  "host": "graph.facebook.com",
  "data_collector": true,
  "kind": "data_collector",
  "lists": [],
  "match": null,
  "company": { "id": "meta", "name": "Meta", "parent": null, "role": "social", "role_label": "Social network",
               "risk": "high", "rated": true, "url": "/v1/company/meta" },
  "company_match": { "name": "graph.facebook.com", "match": "exact" },
  "list_version": "2026-12-14",
  "updated_at": "2026-12-20T14:51:02Z",
  "sources": [{ "name": "ShadowWhisperer/BlockLists", "url": "https://github.com/ShadowWhisperer/BlockLists", "license": "Unlicense" }]
}
```

`kind` is one of `data_collector`, `scam`, `adult`, `gambling`, `service`, `unlisted`, `protected`.

### lookupDomains(_:idempotencyKey:)

Up to 1,000 addresses a request; repeats in the same request are free. An `Idempotency-Key` is made for you and reused
on every retry, so a retry is never counted twice. Pass your own to retry safely across app launches.

```swift
let list = try await privatize.lookupDomains(["graph.facebook.com", "app.appsflyer.com", "example.org"])
list.count     // 3
list.counted   // 3 (0 on an idempotent replay)
for item in list.data { print(item.host, item.kind ?? item.error ?? "") }
```

A name that isn't a hostname comes back as `DomainListItem(host: "bad host", error: "invalid_host")`. The demo key
can't batch (403); use your own key.

### checkLink(_:)

Checks a link's host and each parent domain against public scam, phishing and malware lists (updated hourly).

```swift
let check = try await privatize.checkLink("https://example.com/login")
check.verdict   // "not_listed"
check.note      // "Not on our lists. That doesn't prove it's safe."
```

```json
{ "object": "link_check", "host": "example.com", "verdict": "not_listed", "match": null,
  "note": "Not on our lists. That doesn't prove it's safe.",
  "list_version": "2026-12-20T08:09:26Z", "updated_at": "2026-12-20T15:00:10Z", "sources": [ … ] }
```

A listed link has `verdict: "listed"` and `match: { "name": "scam.test.privatize.app", "match": "exact", "lists": ["scam"] }`.

### checkLinkPrivately(_:)

The same answer as `checkLink`, but we can't see what you check. See [Private link checks](#private-link-checks).

```swift
let check = try await privatize.checkLinkPrivately("https://scam.test.privatize.app/login")
check.isListed    // true with a test key
check.match       // LinkMatch(name: "scam.test.privatize.app", match: "exact", lists: ["scam"])
check.isPrivate   // true
```

### getCompany(_:)

```swift
let meta = try await privatize.getCompany("meta")
meta.does                // "Can link what you do in other apps and sites to your account with it, …"
meta.typicallyCollects   // ["Your advertising ID, if you allowed tracking", "IP address and approximate location", …]
meta.domains             // ["an.facebook.com", "facebook.net", "graph.facebook.com", "graph.instagram.com"]
meta.sdks                // ["meta-sdk"]
```

### listCompanies(q:role:limit:startingAfter:) and companies(q:role:limit:)

One page:

```swift
let page = try await privatize.listCompanies(role: "ads", limit: 20)
page.data.first?.name   // "Adjust"
page.hasMore            // true
```

Every company, page after page:

```swift
for try await company in privatize.companies(role: "attribution") {
    print(company.name, company.parent ?? "")
}
```

### sdks()

Tracking SDKs by package name per ecosystem, with hints for Apple's privacy label and Google's Data safety form.

```swift
let catalog = try await privatize.sdks()
let meta = catalog.sdks.first { $0.id == "meta-sdk" }
meta?.packages["cocoapods"]   // ["FBSDKCoreKit", "FBSDKLoginKit", …]
catalog.hintsByRole["social"]?["apple"]?["types"]   // JSONValue array
```

### listsVersion()

```swift
let v = try await privatize.listsVersion()
v.listVersion          // "2026-12-14"
v.mapVersion           // "21e95084d135"
v.linkFeed?.version    // "2026-12-20T08:09:26Z"
```

### Every answer

Every data answer carries `listVersion`, `updatedAt` and `sources` (which lists answered, and their licences), plus
`response`:

```swift
d.response?.requestID              // Privatize-Request-Id: quote it when you write to us
d.response?.rateLimit?.limit       // RateLimit-Limit
d.response?.rateLimit?.remaining   // RateLimit-Remaining
d.response?.rateLimit?.reset       // RateLimit-Reset, seconds
```

## Errors

Every error is a `PrivatizeError`, built from the API's problem details (RFC 9457):

```swift
do {
    _ = try await privatize.lookupDomain("graph.facebook.com")
} catch let error as PrivatizeError {
    error.status      // 402 (nil when no answer came back)
    error.code        // "insufficient_credit"
    error.title       // "This account's free allowance for the month is used up and it has no credit left."
    error.detail      // what to do about it
    error.requestID   // "req_8fK2"
    error.docURL      // link to this error's documentation
    error.retryAfter  // seconds, when the API said

    if error.isRateLimited { /* wait error.retryAfter seconds */ }
    if error.isInsufficientCredit { /* add credit or raise the spend cap */ }
    if error.isInvalidKey { /* check the key */ }
}
```

| Status | Codes |
|---|---|
| 400 | `invalid_host`, `missing_domains`, `too_many_domains`, `missing_url`, `invalid_url`, `invalid_json` |
| 401 | `missing_key`, `invalid_key` |
| 402 | `insufficient_credit`, `spend_cap_reached` |
| 403 | `demo_key_not_allowed`, `publishable_key_not_allowed`, `origin_not_allowed` |
| 404 | `company_not_found`, `not_found` |
| 409 | `idempotency_key_reused` |
| 429 | `rate_limited`, `test_limit` |
| 5xx | `internal_error` (and `http_502` and so on when the answer isn't problem+json) |
| none | `connection_error`, `timeout` |

Checks the library makes before sending (an empty or oversized batch, a link with no hostname) throw the same codes
with `status == nil`.

## Retries

Retried for you: 429, 500, 502, 503, 504 and network errors (a dropped connection, a timeout), up to `maxRetries`
times (default 2) with exponential backoff and jitter (0.5 s, 1 s, … up to 8 s). When the API says how long to wait
(`retry_after` in the problem body, or the `Retry-After` header) the client waits exactly that long; if that is longer
than `maxRetryAfter` (60 s), it throws at once so you can decide. Other 4xx answers are never retried. The
`Idempotency-Key` stays the same across retries. Cancelling the task stops it without a retry.

## Test mode

Keys that start with `pvz_test_` get fixed answers, are never billed and allow 10,000 calls a day:

| Input | Answer |
|---|---|
| `graph.facebook.com` | Meta, Social network |
| `ad.doubleclick.net` | Google Ads |
| `app.appsflyer.com` | AppsFlyer |
| `scam.test.privatize.app` | link check: listed (scam) |
| `error-429.test.privatize.app` | 429 `rate_limited` |
| `error-402.test.privatize.app` | 402 `insufficient_credit` |
| `error-500.test.privatize.app` | 500 `internal_error` |
| anything else | unlisted |

`privatize.testMode` is true for a test key.

## Private link checks

With `checkLinkPrivately`, we can't see what you check. Your device works out a fingerprint (a SHA-256 hash) of the
link's address and of each address above it (`login.example.com`, then `example.com`), and sends us only the first 5
characters of one fingerprint. Thousands of addresses share those 5 characters, and we add random padding so even the
size of our answer gives nothing away. We send back every listed fingerprint that starts with them, and your device
compares them with its own. The link itself never leaves your device.

It can take one request per address level (it stops at the first listed one), so it may count as more than one link
check. Addresses with international characters are converted with Punycode; a few rare characters that browsers map
differently (full-width letters, ß) may give a different fingerprint than the API's own check.

## Offline

Not in the Swift library yet. `downloadSnapshot()` returns the weekly snapshot's gzip bytes; the JavaScript and Python
libraries can answer lookups from it locally today.

## Privacy

The library sends only what each call needs and stores nothing. The API counts requests and never stores what you
looked up or checked.

## Tests

```sh
swift build
swift test                                                   # unit tests against a mock
PRIVATIZE_INTEGRATION=1 swift test --filter IntegrationTests # against http://localhost:8917 (or PRIVATIZE_API_BASE)
```

## Dependencies

None. Foundation and CryptoKit only.

## License

MIT. Copyright 2026 The Okay Company. See [LICENSE](LICENSE).
