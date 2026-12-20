# Privatize for Go

Name the companies your house talks to. This is the Go client for the Privatize API: find out which company is
behind an address, check links for scams (privately, if you like), and read what data collectors typically collect.

- Standard library only. Go 1.23 or later.
- Typed results, retries with backoff, safe batch retries, offline lookups.
- MIT licence.

## Install

Not published yet: the module path will be `github.com/theokayco/privatize/libraries/go` (coming soon). Until then,
use it from a local checkout:

```sh
go mod edit -require=github.com/theokayco/privatize/libraries/go@v0.0.0
go mod edit -replace=github.com/theokayco/privatize/libraries/go=/path/to/privatize/libraries/go
```

## Quickstart (60 seconds)

The demo key works without signing up (10 requests a minute, real data):

```go
package main

import (
	"context"
	"fmt"
	"log"

	privatize "github.com/theokayco/privatize/libraries/go"
)

func main() {
	client, err := privatize.NewClient("pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01")
	if err != nil {
		log.Fatal(err)
	}
	d, err := client.LookupDomain(context.Background(), "graph.facebook.com")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(d.Company.Name, "·", d.Company.RoleLabel) // Meta · Social network
}
```

For your own key, leave the key empty and set `PRIVATIZE_API_KEY`. Set `PRIVATIZE_API_BASE` (or use
`WithBaseURL`) to talk to another server, such as the local one at `http://localhost:8917`.

```go
client, err := privatize.NewClient("",              // reads PRIVATIZE_API_KEY
	privatize.WithTimeout(10*time.Second),          // per attempt, default 30 s
	privatize.WithMaxRetries(3),                    // default 2
)
```

## Every method

Every method takes a `context.Context`. Every result carries `ListVersion`, `UpdatedAt` and `Sources` (which lists
answered), and `Response` with the request id (`Response.RequestID`, from `Privatize-Request-Id`) and the rate limit
(`Response.RateLimit`: `Limit`, `Remaining`, `Reset` in seconds; -1 when a header was empty). The JSON field names are
the API's, so `json.Marshal(result)` gives the shapes below.

### LookupDomain(ctx, host)

```go
d, err := client.LookupDomain(ctx, "graph.facebook.com")
```

```json
{
  "object": "domain",
  "host": "graph.facebook.com",
  "data_collector": true,
  "kind": "data_collector",
  "lists": [],
  "match": null,
  "company": {
    "id": "meta", "name": "Meta", "parent": "", "role": "social", "role_label": "Social network",
    "risk": "high", "rated": true, "url": "/v1/company/meta"
  },
  "company_match": { "name": "graph.facebook.com", "match": "exact" },
  "list_version": "2026-12-14",
  "updated_at": "2026-12-20T14:51:02Z",
  "sources": [{ "name": "ShadowWhisperer/BlockLists", "url": "https://github.com/ShadowWhisperer/BlockLists", "license": "Unlicense", "used_for": ["data_collectors", "scam", "adult", "gambling"] }]
}
```

`Kind` is one of `data_collector`, `scam`, `adult`, `gambling`, `service`, `unlisted`, `protected`. A company's `ID`,
`Parent` and `Risk` are `""` where the API sends `null`. `Risk` is Privatize's rating of this kind of service, not a
finding about the company.

### LookupDomains(ctx, hosts, params)

Up to 1,000 addresses a request; repeats in one request count once. An `Idempotency-Key` is made for you and reused
on every retry, so a retry is never counted twice. Pass your own to retry across restarts.

```go
list, err := client.LookupDomains(ctx, []string{"graph.facebook.com", "app.appsflyer.com", "example.org"},
	&privatize.LookupDomainsParams{IdempotencyKey: "order-1234"}) // params may be nil
for _, d := range list.Data {
	fmt.Println(d.Host, d.Kind)
}
```

```json
{ "object": "list", "count": 3, "counted": 3, "data": [ { "host": "graph.facebook.com", "kind": "data_collector", "...": "..." } ],
  "list_version": "2026-12-14", "updated_at": "…", "sources": [] }
```

Names that aren't hostnames come back as `{ "host": "bad host", "error": "invalid_host" }` (`d.Error`). The demo key
can't batch; use a free key.

### CheckLink(ctx, url)

```go
r, err := client.CheckLink(ctx, "https://example.com/login")
```

```json
{ "object": "link_check", "host": "example.com", "verdict": "not_listed", "match": null,
  "note": "Not on our lists. That doesn't prove it's safe.",
  "list_version": "2026-12-20T08:09:26Z", "updated_at": "2026-12-20T15:00:10Z", "sources": [] }
```

A listed link has `"verdict": "listed"` and `"match": { "name": "scam.test.privatize.app", "match": "exact", "lists": ["scam"] }`.

### CheckLinkPrivately(ctx, url)

The same answer as `CheckLink`, but we can't see what you check.

```go
r, err := client.CheckLinkPrivately(ctx, "https://login.example.com/reset")
if r.Verdict == "listed" {
	fmt.Println("On", r.Match.Lists, "as", r.Match.Name)
}
```

How it works, in plain words: your computer works out a fingerprint (a SHA-256 hash) of the link's address and of each
domain above it. It sends us only the first 5 characters of a fingerprint. Thousands of different addresses share
those 5 characters, so they don't tell us which one you mean. We send back every listed fingerprint that starts with
them, plus some random padding so even the size of the answer gives nothing away, and your computer compares them.
The link itself never leaves your machine. `r.Private` is `true`.

It makes one request for each domain it has to check (most specific first, stopping at the first one that's listed),
and each request counts as a link check.

### GetCompany(ctx, id)

```go
c, err := client.GetCompany(ctx, "meta")
```

```json
{
  "object": "company", "id": "meta", "name": "Meta", "parent": "", "data_collector": true,
  "role": "social", "role_label": "Social network", "risk": "high", "rated": true,
  "does": "Can link what you do in other apps and sites to your account with it, and use that to pick ads for you.",
  "typically_collects": ["Your advertising ID, if you allowed tracking", "IP address and approximate location", "…"],
  "domains": ["an.facebook.com", "facebook.net", "graph.facebook.com", "graph.instagram.com"],
  "sdks": ["meta-sdk"],
  "list_version": "2026-12-14", "updated_at": "2026-12-20T14:51:02Z", "sources": []
}
```

### ListCompanies(ctx, params) and Companies(ctx, params)

One page:

```go
page, err := client.ListCompanies(ctx, &privatize.ListCompaniesParams{Role: "ads", Limit: 20})
// page.Data []CompanySummary, page.HasMore bool
```

Every company, page after page:

```go
for co, err := range client.Companies(ctx, &privatize.ListCompaniesParams{Q: "google"}) {
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(co.ID, co.Name, co.RoleLabel)
}
```

```json
{ "object": "list", "has_more": true, "data": [
  { "id": "adjust", "name": "Adjust", "parent": "AppLovin", "role": "attribution", "role_label": "Ad tracking", "risk": "medium", "rated": true, "url": "/v1/company/adjust" } ],
  "list_version": "2026-12-14", "updated_at": "…", "sources": [] }
```

### Sdks(ctx)

Tracking SDKs by package name for each ecosystem, with hints for Apple's privacy label and Google's Data safety form.

```go
s, err := client.Sdks(ctx)
for _, sdk := range s.SDKs {
	fmt.Println(sdk.Name, sdk.Packages["npm"], sdk.Packages["gradle"])
}
```

### ListsVersion(ctx)

```go
v, err := client.ListsVersion(ctx)
// v.ListVersion "2026-12-14", v.MapVersion "21e95084d135", v.LinkFeed.Version "2026-12-20T08:09:26Z"
```

## Offline lookups

Answer `LookupDomain` on your own machine from the weekly snapshot (free). Nothing you look up leaves the machine, and
the answers are the same as the API's: `offline` is a port of the reference algorithm and is tested against it.

```go
import "github.com/theokayco/privatize/libraries/go/offline"

b, err := offline.Download(ctx, offline.DownloadOptions{SaveTo: "privatize-snapshot.json.gz"}) // once a week
snap, err := offline.LoadBytes(b)            // or offline.Load("privatize-snapshot.json.gz")
d, err := snap.LookupDomain("graph.facebook.com") // *privatize.Domain, the same type the client returns
list, err := snap.LookupDomains([]string{"a.com", "b.com"})
fmt.Println(snap.ListVersion, snap.Companies())
```

One known gap: Go's standard library has no Unicode normalisation, so an internationalised name typed in decomposed
form (rare) can differ from the API's answer.

## Errors

Every error is a `*privatize.Error`, built from the API's RFC 9457 problem details:

```go
d, err := client.LookupDomain(ctx, "example.org")
var e *privatize.Error
if errors.As(err, &e) {
	fmt.Println(e.Status, e.Code, e.Title, e.Detail, e.RequestID, e.DocURL)
}
switch {
case privatize.IsRateLimited(err):        // 429: wait e.RetryAfter
case privatize.IsInsufficientCredit(err): // 402: free allowance used and no credit, or spend cap reached
case privatize.IsInvalidKey(err):         // 401: missing, unknown or revoked key
}
```

| Field | Meaning |
|---|---|
| `Status` | HTTP status; 0 when no answer came back or the library caught it before sending |
| `Code` | Stable code: `invalid_key`, `missing_key`, `rate_limited`, `insufficient_credit`, `spend_cap_reached`, `invalid_host`, `too_many_domains`, `company_not_found`, `demo_key_not_allowed`, `connection_error`, `timeout`, … |
| `Title`, `Detail` | What happened and what to do, in plain words |
| `RequestID` | Quote it when you write to us |
| `DocURL` | The problem's `type`: this error's documentation |
| `RetryAfter` | How long the API asked you to wait, when it said |

Network failures and timeouts have `Code` `connection_error` or `timeout` and wrap the cause (`errors.Unwrap`). If you
cancel the context, you get the context's own error back.

## Retries

Requests that fail with 429, 500, 502, 503 or 504, or with a network error, are retried up to `WithMaxRetries` times
(default 2) with exponential backoff and jitter (500 ms doubling, up to 8 s). When the API says how long to wait
(`Retry-After` header or `retry_after` in the body) the client waits exactly that, unless it is longer than
`WithMaxRetryAfter` (default 60 s), in which case it returns the error at once. Other 4xx errors are never retried.
`LookupDomains` sends the same `Idempotency-Key` on every retry.

## Test mode

Keys that start with `pvz_test_` give fixed answers, free and never billed, so tests and CI are predictable
(`client.TestMode()` is true):

| Ask about | Answer |
|---|---|
| `graph.facebook.com` | Meta, data collector |
| `ad.doubleclick.net` | Google Ads, data collector |
| `app.appsflyer.com` | AppsFlyer, data collector |
| `scam.test.privatize.app` | link check: listed (scam) |
| `error-429.test.privatize.app` | a 429 `rate_limited` error |
| `error-402.test.privatize.app` | a 402 `insufficient_credit` error |
| `error-500.test.privatize.app` | a 500 `internal_error` error |
| anything else | unlisted |

## Tests

```sh
go test ./...                                                   # unit tests against a local mock, plus offline parity
PRIVATIZE_INTEGRATION=1 go test -run Integration -v .           # against http://localhost:8917 with the demo key
```

## Dependencies

None. Standard library only.

## Licence

MIT. Copyright 2026 The Okay Company. The data the API serves has its own licences, listed in every answer's `sources`.
