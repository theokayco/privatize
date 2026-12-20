# Privatize for JavaScript and TypeScript

Name the companies your house talks to. Look up which company is behind an address, check links against public scam
lists (privately, if you like), and read what a company typically collects.

Works in Node 20+, Deno, Bun, browsers and Workers. Types included. **Dependencies: none.**

## Install

Not published yet: the npm package `@privatize/api` is coming soon. Until then, install from a local copy:

```sh
npm install /path/to/privatize/libraries/js
```

## 60-second quickstart

The demo key works without signing up (10 requests a minute, real data):

```js
import Privatize from "@privatize/api";

const privatize = new Privatize("pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01");
const d = await privatize.lookupDomain("graph.facebook.com");
console.log(`${d.company.name} · ${d.company.role_label}`); // Meta · Social network
```

For real traffic, get a free key (no card) from the developer dashboard and keep it in `PRIVATIZE_API_KEY`:

```js
const privatize = new Privatize(); // reads PRIVATIZE_API_KEY (and PRIVATIZE_API_BASE, if set)
```

Options: `new Privatize({ apiKey, baseUrl, timeout: 30_000, maxRetries: 2 })`. `timeout` is in milliseconds, per attempt.

## Every method

Answers keep the API's field names. Every data answer carries `list_version`, `updated_at` and `sources`, and, kept out
of `JSON.stringify`, `requestId` (quote it when you write to us), `rateLimit` and `lastResponse`.

### lookupDomain(host)

Which company is behind an address, and which lists name it. Accepts a hostname or a whole link.

```js
const d = await privatize.lookupDomain("graph.facebook.com");
```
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
  "sources": [{ "name": "ShadowWhisperer/BlockLists", "url": "…", "license": "Unlicense", "used_for": ["data_collectors", "scam", "adult", "gambling"] }]
}
```
`lists` names the public lists the address is on (`data_collectors`, `scam`, `adult`, `gambling`) and `match` says
which name matched; here Meta is named by Privatize's company map rather than a public list. `kind` is one of `data_collector`, `scam`, `adult`, `gambling`, `service`, `unlisted`, `protected` (hosts people rely
on, never reported). `risk` is Privatize's rating of that kind of service, not a finding about the company.

### lookupDomains(hosts, { idempotencyKey })

Up to 1,000 addresses a request; repeats in the same request count once. An `Idempotency-Key` is made for you (or pass
your own) and reused on every retry, so a retry is never counted twice. Needs a secret or test key (not the demo key).

```js
const r = await privatize.lookupDomains(["graph.facebook.com", "app.appsflyer.com", "example.org"]);
// { object: "list", count: 3, counted: 3, data: [ {host, data_collector, kind, lists, match, company}, … ], list_version, updated_at, sources }
```

### checkLink(url)

Checks a link's host and each parent domain against public scam, phishing and malware lists (updated hourly).

```js
const c = await privatize.checkLink("https://example.com/login");
```
```json
{ "object": "link_check", "host": "example.com", "verdict": "not_listed", "match": null,
  "note": "Not on our lists. That doesn't prove it's safe.",
  "list_version": "2026-12-20T08:09:26Z", "updated_at": "2026-12-20T15:00:10Z", "sources": […] }
```
A listed link has `"verdict": "listed"` and `"match": { "name": "…", "match": "exact" | "domain", "lists": ["scam"] }`.

### checkLinkPrivately(url)

The same answer as `checkLink`, but **we can't see what you check**. See [Private link checks](#private-link-checks).

```js
const c = await privatize.checkLinkPrivately("https://scam.test.privatize.app/login"); // with a test key
// { object: "link_check", host: "scam.test.privatize.app", verdict: "listed",
//   match: { name: "scam.test.privatize.app", match: "exact", lists: ["scam"] }, note: "…", private: true, list_version, updated_at, sources }
```

### getCompany(id)

```js
const meta = await privatize.getCompany("meta");
```
```json
{ "object": "company", "id": "meta", "name": "Meta", "parent": null, "data_collector": true, "role": "social",
  "role_label": "Social network", "risk": "high", "rated": true,
  "does": "Can link what you do in other apps and sites to your account with it, and use that to pick ads for you.",
  "typically_collects": ["Your advertising ID, if you allowed tracking", "IP address and approximate location", "…"],
  "domains": ["an.facebook.com", "facebook.net", "graph.facebook.com", "graph.instagram.com"],
  "sdks": ["meta-sdk"], "list_version": "2026-12-14", "updated_at": "…", "sources": […] }
```

### listCompanies({ q, role, limit, startingAfter })

Await it for one page, or iterate it for every company (pages are fetched as you go):

```js
const page = await privatize.listCompanies({ role: "ads", limit: 20 });
// { object: "list", data: [ { id: "adjust", name: "Adjust", parent: "AppLovin", role: "attribution", role_label: "Ad tracking", risk: "medium", rated: true, url: "/v1/company/adjust" }, … ], has_more: true, … }

for await (const company of privatize.listCompanies({ role: "ads" })) console.log(company.name);
const firstFifty = await privatize.listCompanies().autoPagingToArray({ limit: 50 });
```

### sdks()

Tracking SDKs by package name per ecosystem (npm, CocoaPods, SwiftPM, Gradle, …), with hints for Apple's privacy label
and Google's Data safety form: `{ list_version, map_version, updated_at, sources, license, hints_by_role, sdks: [ { id, company, name, npm: […], cocoapods: […], … } ] }`.

### listsVersion()

```json
{ "list_version": "2026-12-14", "map_version": "21e95084d135", "updated_at": "2026-12-20T14:51:02Z", "sources": […],
  "link_feed": { "version": "2026-12-20T08:09:26Z", "updated_at": "2026-12-20T15:00:10Z" }, "snapshot": "…/v1/snapshot" }
```

## Offline lookups

Answer `lookupDomain` on your own machine from the free weekly snapshot, with the same algorithm the API uses. Nothing
you look up leaves the machine.

```js
import { loadSnapshot, downloadSnapshot } from "@privatize/api/offline";

await downloadSnapshot({ saveTo: "privatize-snapshot.json.gz" });   // once a week is plenty
const offline = await loadSnapshot("privatize-snapshot.json.gz");   // or loadSnapshot() to download into memory
const d = await offline.lookupDomain("graph.facebook.com");         // same shape as the API's answer
const many = await offline.lookupDomains(["doubleclick.net", "example.org"]);
```

The lookup code is a copy of the reference in `lists/lib/lookup.mjs` (also exported as `@privatize/api/lookup`);
tests check it still matches, and that its answers equal the reference on thousands of real names.

## Errors

Everything thrown is a `PrivatizeError`, built from the API's RFC 9457 problem details:

```js
import { PrivatizeError, RateLimitError } from "@privatize/api";

try {
  await privatize.lookupDomain("graph.facebook.com");
} catch (e) {
  if (e instanceof PrivatizeError) {
    e.status;     // 401
    e.code;       // "invalid_key"
    e.title;      // "That isn't a Privatize API key."
    e.detail;     // "Keys start with pvz_live_ or pvz_test_. Check for a missing character."
    e.requestId;  // "req_0KSQ6iNcbG7I1qao"
    e.docUrl;     // the problem's type: a link to this error in the docs
    e.isInvalidKey; e.isRateLimited; e.isInsufficientCredit; // helpers
  }
}
```

Subclasses by status: `InvalidRequestError` (400, 413, and checks made before sending), `AuthenticationError` (401),
`InsufficientCreditError` (402), `PermissionDeniedError` (403), `NotFoundError` (404), `ConflictError` (409),
`RateLimitError` (429), `APIError` (5xx), `APIConnectionError` (no answer: `code` is `connection_error` or `timeout`,
`status` is null).

## Retries

Requests that fail with 429, 500, 502, 503, 504 or a network error are retried up to `maxRetries` times (default 2),
with exponential backoff and jitter (0.5 s, 1 s, … up to 8 s). When the API says how long to wait (`Retry-After` or
`retry_after`), the client waits exactly that, up to 60 seconds (`maxRetryAfter`); longer than that, it throws so you
can decide. Other 4xx errors are never retried. `lookupDomains` keeps the same `Idempotency-Key` across retries.

Rate limits come with every answer: `d.rateLimit` is `{ limit, remaining, reset }` (reset in seconds).

## Test mode

Keys that start with `pvz_test_` give fixed answers, are free and never billed (`privatize.testMode` is `true`):

| Ask about | Answer |
|---|---|
| `graph.facebook.com` | Meta (Social network) |
| `ad.doubleclick.net` | Google Ads |
| `app.appsflyer.com` | AppsFlyer |
| `scam.test.privatize.app` | link check: listed (scam) |
| `error-429.test.privatize.app` | a 429 `rate_limited` error, to test your handling |
| `error-402.test.privatize.app`, `error-500.test.privatize.app` | 402 `insufficient_credit`, 500 `internal_error` |
| anything else | unlisted |

## Private link checks

A plain link check sends us the link. A private check doesn't. In plain words: your app turns the link's address into
a fingerprint (a SHA-256 hash) on your device, and sends us only the first 5 characters of it. Thousands of addresses
share those 5 characters, so we can't tell which one you mean. We send back every listed fingerprint that starts with
them, plus some random padding so even the size of the answer says nothing, and your device compares them locally.
**We can't see what you check**, and we don't store or log it either.

It's one request for the address and one for each parent domain it needs to compare (it stops at the first listed
one), so it can count as a few link checks instead of one.

## Development

```sh
npm test                    # unit tests against a local mock (node --test)
npm run test:integration    # against http://localhost:8917 with the demo key (PRIVATIZE_API_BASE to change)
```

## Licence

MIT. Copyright 2026 The Okay Company. The data the API answers with has its own licences, listed in every answer's
`sources`.
