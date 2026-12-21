# Privatize API libraries

Find and block data collectors. Five small clients for the Privatize API, each with typed answers, retries,
idempotency, private link checks and clear errors. **No dependencies** in any of them. MIT licence.

| Language | Package | Folder | Needs | Offline lookups |
|---|---|---|---|---|
| JavaScript / TypeScript | [`@privatize/api`](https://www.npmjs.com/package/@privatize/api) on npm | [js/](js/) | Node 20+, Deno, Bun, browsers, Workers | yes |
| Python | [`privatize-api`](https://pypi.org/project/privatize-api/) on PyPI (import `privatize`) | [python/](python/) | Python 3.9+ | yes |
| Go | `github.com/theokayco/privatize/libraries/go` | [go/](go/) | Go 1.23+ | yes |
| Swift | `Privatize` (Swift Package Manager) | [swift/](swift/) | iOS 15+, macOS 12+ | no |
| Kotlin / Java | `app.privatize:privatize-kotlin` (Maven, not published yet) | [kotlin/](kotlin/) | JVM 11+ | no |

The same lookup in each, with the demo key (no sign-up, 10 requests a minute):

**JavaScript**
```js
const privatize = new Privatize("pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01");
const d = await privatize.lookupDomain("graph.facebook.com");
console.log(`${d.company.name} · ${d.company.role_label}`); // Meta · Social network
```

**Python**
```python
privatize = Privatize("pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01")
d = privatize.lookup_domain("graph.facebook.com")
print(f"{d.company.name} · {d.company.role_label}")  # Meta · Social network
```

**Go**
```go
client, _ := privatize.NewClient("pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01")
d, _ := client.LookupDomain(ctx, "graph.facebook.com")
fmt.Println(d.Company.Name, "·", d.Company.RoleLabel) // Meta · Social network
```

**Swift**
```swift
let privatize = try Privatize(apiKey: "pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01")
let d = try await privatize.lookupDomain("graph.facebook.com")
print("\(d.company!.name) · \(d.company!.roleLabel)") // Meta · Social network
```

**Kotlin**
```kotlin
val privatize = Privatize("pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01")
val d = privatize.lookupDomain("graph.facebook.com")
println("${d.company?.name} · ${d.company?.roleLabel}") // Meta · Social network
```

## What every library does

- `lookupDomain`, `lookupDomains` (up to 1,000, with an Idempotency-Key reused on retries), `checkLink`,
  `checkLinkPrivately`, `getCompany`, `listCompanies` with automatic paging, `sdks`, `listsVersion` (named the way
  each language names things).
- Every answer carries `list_version`, `updated_at`, `sources`, the request id and the rate-limit headers.
- Errors built from the API's problem details, with `status`, `code`, `title`, `detail`, request id and a docs link,
  plus helpers for rate limits, missing credit and invalid keys.
- Retries with backoff and jitter on 429, 500, 502, 503, 504 and network errors, waiting as long as the API asks.
- **Private link checks:** we can't see what you check. Only the first 5 characters of a fingerprint leave the device.

## For maintainers

- Hosts live in one constant per library. Change them in `platform.json`, then run `node libraries/tools/sync-hosts.mjs`
  (`--check` fails when a library is out of date).
- `node libraries/tools/make-parity.mjs` rewrites the expected offline answers from the reference algorithm
  (`lists/lib/lookup.mjs`) after a list update; the JS, Python and Go suites compare against them.
  `tools/fixtures/parity-real.json.gz` holds a sample of the real lists and company map, so it carries their licences
  (CC BY 3.0 for AdAway, Unlicense for ShadowWhisperer, CC BY-SA 4.0 for the company map).
- Published: `@privatize/api` on npm and `privatize-api` on PyPI (the import stays `privatize`; `privatize` itself is
  taken by an unrelated project). Not yet: `app.privatize` on Maven Central.
- The Kotlin library hasn't been compiled yet: there is no Kotlin compiler or Gradle on the build Mac.
