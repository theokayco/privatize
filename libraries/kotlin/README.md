# Privatize for Kotlin and Java

Name the companies your house talks to. This library asks the Privatize API which company is behind an address,
checks links against public scam lists (privately, if you like), and reads company profiles.

- JVM 11 or later, from Kotlin or Java: servers, desktop apps, build tools. Not Android (it has no `java.net.http`).
- Uses the JDK's `java.net.http.HttpClient`. No other libraries.
- MIT licence. Copyright 2026 The Okay Company.

> **Not compiled on this machine.** There was no Kotlin compiler or Gradle on the Mac this was written on, and nothing
> was installed to get one. The code was reviewed by hand, and its trickiest parts (the JSON parser and the host-name
> rules used for private link checks) were checked by running a line-for-line Java copy against the shared test
> fixtures: 50 of 50 tricky inputs and 4,805 of 4,805 real names gave the same answer as the reference. Run
> `gradle test` once before relying on it.

## Install

Coming soon to Maven Central as `app.privatize:privatize-kotlin` (not registered yet).

Until then, use it from a checkout of github.com/theokayco/privatize:

```kotlin
// settings.gradle.kts of your project
includeBuild("../privatize/libraries/kotlin")

// build.gradle.kts
dependencies { implementation("app.privatize:privatize-kotlin:0.1.0") }
```

or run `gradle publishToMavenLocal` in `libraries/kotlin` and add `mavenLocal()` to your repositories.

## Quickstart (60 seconds)

The demo key works without signing up: real data, 10 requests a minute.

```kotlin
import app.privatize.Privatize

fun main() {
    val privatize = Privatize("pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01")
    val d = privatize.lookupDomain("graph.facebook.com")
    println("${d.company?.name} · ${d.company?.roleLabel}") // Meta · Social network
}
```

For your own key, set `PRIVATIZE_API_KEY` and call `Privatize()`. Secret keys (`pvz_live_sk_…`) belong on servers only.

```kotlin
val privatize = Privatize(
    apiKey = null,                          // PRIVATIZE_API_KEY
    baseUrl = null,                         // PRIVATIZE_API_BASE, then the production API
    timeout = Duration.ofSeconds(30),       // per attempt
    maxRetries = 2,
)
```

From Java: `new Privatize("pvz_…")` and the same method names. Calls block the calling thread; in an app, run them on
a background thread (for example `withContext(Dispatchers.IO) { … }`).

## Every method

Each answer is a data class. Every one carries `listVersion`, `updatedAt` and `sources` (which lists answered), and
`response` with the request id (`response.requestId`, from `Privatize-Request-Id`), the status and the rate limits
(`response.rateLimit.limit / remaining / reset`).

### lookupDomain(host)

```kotlin
val d = privatize.lookupDomain("graph.facebook.com")
```
```text
Domain(host=graph.facebook.com, dataCollector=true, kind=data_collector, lists=[], match=null,
       company=CompanySummary(id=meta, name=Meta, parent=null, role=social, roleLabel=Social network,
                              risk=high, rated=true, url=/v1/company/meta),
       companyMatch=CompanyMatch(name=graph.facebook.com, match=exact),
       listVersion=2026-12-14, updatedAt=2026-12-20T14:51:02Z, sources=[Source(name=ShadowWhisperer/BlockLists, …), …],
       error=null, response=ResponseInfo(statusCode=200, requestId=req_2XYbARZywbOvu8vE,
                                         rateLimit=RateLimit(limit=10, remaining=8, reset=46), …))
```
`kind` is one of `data_collector`, `scam`, `adult`, `gambling`, `service`, `unlisted`, `protected` (hosts people rely
on, never reported). `risk` is Privatize's rating of that kind of service, not a finding about the company.

### lookupDomains(hosts, idempotencyKey = null)

Up to 1,000 addresses a request. Repeats in one request count once. An `Idempotency-Key` is made for you (or pass
your own) and sent again on every retry, so a retried request is never counted twice. Not for the demo key.

```kotlin
val batch = privatize.lookupDomains(listOf("graph.facebook.com", "app.appsflyer.com", "example.org"))
batch.data.forEach { println("${it.host}: ${it.company?.name ?: it.kind}") }
```
```text
DomainList(count=3, counted=3, data=[Domain(host=graph.facebook.com, …), Domain(host=app.appsflyer.com, …),
           Domain(host=example.org, kind=unlisted, company=null, …)], listVersion=2026-12-14, …)
```
A name that isn't a hostname comes back as `Domain(host=…, error=invalid_host, …)` inside the list.

### checkLink(url)

```kotlin
val check = privatize.checkLink("https://example.com/login")
```
```text
LinkCheck(host=example.com, verdict=not_listed, match=null,
          note=Not on our lists. That doesn't prove it's safe., isPrivate=false,
          listVersion=2026-12-20T08:09:26Z, updatedAt=2026-12-20T15:00:10Z, sources=[…], response=…)
```
For a listed link: `verdict=listed, match=LinkMatch(name=…, match=exact|domain, lists=[scam])`, and `check.listed` is true.

### checkLinkPrivately(url)

The same answer as `checkLink`, but **we can't see what you check**.

In plain words: your computer turns the link's address into a fingerprint (a SHA-256 hash) and sends us only the first
5 characters of it. Many addresses share those 5 characters, so we send back every listed fingerprint that starts with
them, plus some random filler so the size of the answer gives nothing away. Your computer then compares the full
fingerprints itself. The link never leaves your computer.

```kotlin
val check = privatize.checkLinkPrivately("https://login.example.com/pay")
if (check.listed) println("Careful: ${check.match?.name} is on ${check.match?.lists}")
```
```text
LinkCheck(host=login.example.com, verdict=not_listed, match=null, note=…, isPrivate=true, listVersion=…, …)
```
Technical detail: the host and each parent domain (`login.example.com`, `example.com`) are hashed; one
`GET /v1/check/range/{first 5 hex}` with `Privatize-Padding: true` is made per different prefix, most specific name
first, stopping at the first listed one. Each range call counts as one link check. `checkRange(prefix)` is there too.

### getCompany(id)

```kotlin
val meta = privatize.getCompany("meta")
```
```text
Company(id=meta, name=Meta, parent=null, dataCollector=true, role=social, roleLabel=Social network, risk=high,
        rated=true, does=Can link what you do in other apps and sites to your account with it, and use that to pick ads for you.,
        typicallyCollects=[Your advertising ID, if you allowed tracking, IP address and approximate location, …],
        domains=[an.facebook.com, facebook.net, graph.facebook.com, graph.instagram.com], sdks=[meta-sdk],
        listVersion=2026-12-14, …)
```

### listCompanies(q, role, limit, startingAfter) and companies(…)

One page:

```kotlin
val page = privatize.listCompanies(role = "ads", limit = 2)
```
```text
CompanyList(data=[CompanySummary(id=…, name=…, role=ads, roleLabel=…, …), …], hasMore=true, listVersion=2026-12-14, …)
```

Every company, fetched page by page as you go:

```kotlin
privatize.companies(role = "attribution").forEach { println(it.name) }
val firstTen = privatize.companies().take(10).toList()
```

### sdks()

Tracking SDKs by package name per ecosystem, with hints for Apple's privacy label and Google's Data safety form.

```kotlin
val s = privatize.sdks()
s.sdks.first() // {id=meta-sdk, company=meta, name=Meta (Facebook) SDK, npm=[react-native-fbsdk-next, …], cocoapods=[…], …}
s.hintsByRole["social"]
```

### listsVersion()

```kotlin
val v = privatize.listsVersion()
```
```text
ListsVersion(listVersion=2026-12-14, mapVersion=21e95084d135, updatedAt=2026-12-20T14:51:02Z, sources=[…],
             linkFeedVersion=2026-12-20T08:09:26Z, linkFeedUpdatedAt=2026-12-20T15:00:10Z, snapshot=…/v1/snapshot, …)
```

## Errors

Everything this library throws is a `PrivatizeException`, built from the API's problem details (RFC 9457):

```kotlin
try {
    privatize.lookupDomain("graph.facebook.com")
} catch (e: PrivatizeException) {
    println("${e.status} ${e.code}: ${e.title} ${e.detail}")
    println("Quote this when you write to us: ${e.requestId}")
    println("More: ${e.docUrl}")
    when {
        e.isRateLimited -> println("Slow down; try again in ${e.retryAfter}")
        e.isInsufficientCredit -> println("Out of free lookups and credit")
        e.isInvalidKey -> println("Check the key")
    }
}
```

| Class | When |
|---|---|
| `InvalidRequestException` | 400 or 413; also before sending (status `null`), e.g. more than 1,000 domains |
| `AuthenticationException` | 401: missing, unknown or revoked key (`isInvalidKey`) |
| `InsufficientCreditException` | 402: free allowance used and no credit, or spend cap reached (`isInsufficientCredit`) |
| `PermissionDeniedException` | 403: this key can't be used here (the demo key can't batch, for example) |
| `NotFoundException` | 404: no such company |
| `ConflictException` | 409: an Idempotency-Key reused with a different body |
| `RateLimitException` | 429 after retries ran out (`isRateLimited`, `retryAfter`) |
| `ApiException` | 5xx after retries ran out |
| `ApiConnectionException` | no answer: `code` is `connection_error` or `timeout`, status `null` |

## Retries

Requests that fail with 429, 500, 502, 503, 504 or a network error are retried up to `maxRetries` times (default 2),
waiting 0.5 s, then 1 s, … (at most 8 s), each with random jitter. When the API says how long to wait (`Retry-After`
header or `retry_after` in the problem), the client waits exactly that, up to `maxRetryAfter` (60 s); longer, and it
gives up at once and tells you. Other 4xx errors are never retried. `lookupDomains` sends the same Idempotency-Key on
every attempt.

## Test mode

Keys starting `pvz_test_` give fixed answers, are free and are never billed (`privatize.testMode` is true):

| Ask about | Answer |
|---|---|
| `graph.facebook.com` | Meta, Social network |
| `ad.doubleclick.net` | Google Ads |
| `app.appsflyer.com` | AppsFlyer |
| `scam.test.privatize.app` | listed (scam) for `checkLink` and `checkLinkPrivately` |
| `error-429.test.privatize.app` | a 429, to test your error handling (also `error-402…`, `error-500…`) |
| anything else | unlisted |

## Offline lookups

Not in the Kotlin library yet. The JavaScript and Python libraries can answer lookups from the weekly snapshot with
nothing leaving the machine.

## Tests

```sh
gradle test                                                   # unit tests against a local mock
PRIVATIZE_INTEGRATION=1 gradle test --tests '*IntegrationTest*'   # against the local API on localhost:8917
```

## Dependencies

None at runtime besides the Kotlin standard library. Tests use kotlin-test and JUnit 5 (test only, Apache-2.0 and EPL-2.0).
