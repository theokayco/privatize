# Privatize for Python

Name the companies your house talks to. Look up which company is behind an address, check links against public scam
lists (privately, if you like), and read what a company typically collects.

Python 3.9+. Typed (`py.typed`). **Dependencies: none** (standard library only; `hatchling` is used only to build the
package, never installed with it).

## Install

Not published yet: the PyPI package is coming soon. (The name `privatize` is already taken on PyPI by an unrelated
project, so the published name may differ; the import name stays `privatize`.) Until then, install from a local copy:

```sh
pip install /path/to/privatize/libraries/python
```

## 60-second quickstart

The demo key works without signing up (10 requests a minute, real data):

```python
from privatize import Privatize

privatize = Privatize("pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01")
d = privatize.lookup_domain("graph.facebook.com")
print(f"{d.company.name} · {d.company.role_label}")  # Meta · Social network
```

For real traffic, get a free key (no card) from the developer dashboard and keep it in `PRIVATIZE_API_KEY`:

```python
privatize = Privatize()  # reads PRIVATIZE_API_KEY (and PRIVATIZE_API_BASE, if set)
```

Options: `Privatize(api_key, base_url=None, timeout=30.0, max_retries=2)`. `timeout` is in seconds, per attempt.

## Every method

Answers are dicts with the API's field names that also allow attribute access (`d.company.name` and
`d["company"]["name"]` both work). Every data answer carries `list_version`, `updated_at` and `sources`, plus
`request_id` (quote it when you write to us), `rate_limit` and `last_response` as attributes outside the dict.
TypedDicts (`Domain`, `Company`, `CompanySummary`, `LinkCheck`, `HashRange`, `Problem`, …) describe each shape.

### lookup_domain(host)

Which company is behind an address, and which lists name it. Accepts a hostname or a whole link.

```python
d = privatize.lookup_domain("graph.facebook.com")
```
```python
{'object': 'domain', 'host': 'graph.facebook.com', 'data_collector': True, 'kind': 'data_collector',
 'lists': [], 'match': None,
 'company': {'id': 'meta', 'name': 'Meta', 'parent': None, 'role': 'social', 'role_label': 'Social network',
             'risk': 'high', 'rated': True, 'url': '/v1/company/meta'},
 'company_match': {'name': 'graph.facebook.com', 'match': 'exact'},
 'list_version': '2026-12-14', 'updated_at': '2026-12-20T14:51:02Z', 'sources': [...]}
```
`lists` names the public lists the address is on (`data_collectors`, `scam`, `adult`, `gambling`); here Meta is named by
Privatize's company map. `kind` is one of `data_collector`, `scam`, `adult`, `gambling`, `service`, `unlisted`,
`protected` (hosts people rely on, never reported). `risk` rates the kind of service, not the company.

### lookup_domains(hosts, idempotency_key=None)

Up to 1,000 addresses a request; repeats count once. An `Idempotency-Key` is made for you (or pass your own) and reused
on every retry, so a retry is never counted twice. Needs a secret or test key (not the demo key).

```python
r = privatize.lookup_domains(["graph.facebook.com", "app.appsflyer.com", "example.org"])
# {'object': 'list', 'count': 3, 'counted': 3, 'data': [{host, data_collector, kind, lists, match, company}, ...], 'list_version': ..., ...}
```

### check_link(url)

Checks a link's host and each parent domain against public scam, phishing and malware lists (updated hourly).

```python
c = privatize.check_link("https://example.com/login")
# {'object': 'link_check', 'host': 'example.com', 'verdict': 'not_listed', 'match': None,
#  'note': "Not on our lists. That doesn't prove it's safe.", 'list_version': '2026-12-20T08:09:26Z', 'updated_at': ..., 'sources': [...]}
```
A listed link has `'verdict': 'listed'` and `'match': {'name': ..., 'match': 'exact' | 'domain', 'lists': ['scam']}`.

### check_link_privately(url)

The same answer as `check_link`, but **we can't see what you check**. See [Private link checks](#private-link-checks).

```python
c = privatize.check_link_privately("https://scam.test.privatize.app/login")  # with a test key
# {'object': 'link_check', 'host': 'scam.test.privatize.app', 'verdict': 'listed',
#  'match': {'name': 'scam.test.privatize.app', 'match': 'exact', 'lists': ['scam']}, 'note': ..., 'private': True, ...}
```

### get_company(id)

```python
meta = privatize.get_company("meta")
# {'object': 'company', 'id': 'meta', 'name': 'Meta', 'parent': None, 'data_collector': True, 'role': 'social',
#  'role_label': 'Social network', 'risk': 'high', 'rated': True,
#  'does': 'Can link what you do in other apps and sites to your account with it, and use that to pick ads for you.',
#  'typically_collects': ['Your advertising ID, if you allowed tracking', ...],
#  'domains': ['an.facebook.com', 'facebook.net', 'graph.facebook.com', 'graph.instagram.com'], 'sdks': ['meta-sdk'], ...}
```

### list_companies(q=None, role=None, limit=None, starting_after=None)

One page, or every company with `auto_paging_iter()` (pages are fetched as you go):

```python
page = privatize.list_companies(role="ads", limit=20)
# {'object': 'list', 'data': [{'id': 'adjust', 'name': 'Adjust', 'parent': 'AppLovin', 'role': 'attribution', ...}, ...], 'has_more': True, ...}

for company in page.auto_paging_iter():
    print(company.name)

for company in privatize.iter_companies(role="ads"):   # the same, in one step
    ...
```

### sdks()

Tracking SDKs by package name per ecosystem, with hints for Apple's privacy label and Google's Data safety form:
`{'list_version', 'map_version', 'updated_at', 'sources', 'license', 'hints_by_role', 'sdks': [{'id', 'company', 'name', 'npm': [...], 'cocoapods': [...], ...}]}`.

### lists_version()

```python
{'list_version': '2026-12-14', 'map_version': '21e95084d135', 'updated_at': '2026-12-20T14:51:02Z', 'sources': [...],
 'link_feed': {'version': '2026-12-20T08:09:26Z', 'updated_at': '2026-12-20T15:00:10Z'}, 'snapshot': '.../v1/snapshot'}
```

## Offline lookups

Answer `lookup_domain` on your own machine from the free weekly snapshot, with the same algorithm the API uses.
Nothing you look up leaves the machine.

```python
from privatize.offline import download_snapshot, load_snapshot

download_snapshot(save_to="privatize-snapshot.json.gz")    # once a week is plenty
offline = load_snapshot("privatize-snapshot.json.gz")      # or load_snapshot() to download into memory
d = offline.lookup_domain("graph.facebook.com")            # same shape as the API's answer
many = offline.lookup_domains(["doubleclick.net", "example.org"])
```

The lookup is a faithful port of the reference in `lists/lib/lookup.mjs`. Tests check its answers equal the
reference's on tricky inputs and on thousands of real names. One known gap: internationalised names use Unicode NFKC
plus punycode, which matches the browser's rules (UTS 46) for ordinary names but can differ for rare characters.

## Errors

Everything raised is a `PrivatizeError`, built from the API's RFC 9457 problem details:

```python
from privatize import PrivatizeError, RateLimitError

try:
    privatize.lookup_domain("graph.facebook.com")
except PrivatizeError as e:
    e.status       # 401
    e.code         # 'invalid_key'
    e.title        # "That isn't a Privatize API key."
    e.detail       # 'Keys start with pvz_live_ or pvz_test_. Check for a missing character.'
    e.request_id   # 'req_0KSQ6iNcbG7I1qao'
    e.doc_url      # the problem's type: a link to this error in the docs
    e.is_invalid_key, e.is_rate_limited, e.is_insufficient_credit   # helpers
```

Subclasses by status: `InvalidRequestError` (400, 413, and checks made before sending), `AuthenticationError` (401),
`InsufficientCreditError` (402), `PermissionDeniedError` (403), `NotFoundError` (404), `ConflictError` (409),
`RateLimitError` (429), `APIError` (5xx), `APIConnectionError` (no answer: `code` is `connection_error` or `timeout`,
`status` is `None`).

## Retries

Requests that fail with 429, 500, 502, 503, 504 or a network error are retried up to `max_retries` times (default 2),
with exponential backoff and jitter (0.5 s, 1 s, … up to 8 s). When the API says how long to wait (`Retry-After` or
`retry_after`), the client waits exactly that, up to 60 seconds (`max_retry_after`); longer than that, it raises so you
can decide. Other 4xx errors are never retried. `lookup_domains` keeps the same `Idempotency-Key` across retries.

Rate limits come with every answer: `d.rate_limit` is `RateLimit(limit, remaining, reset)` (reset in seconds).

## Test mode

Keys that start with `pvz_test_` give fixed answers, are free and never billed (`privatize.test_mode` is `True`):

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

A plain link check sends us the link. A private check doesn't. In plain words: your program turns the link's address
into a fingerprint (a SHA-256 hash) on your machine, and sends us only the first 5 characters of it. Thousands of
addresses share those 5 characters, so we can't tell which one you mean. We send back every listed fingerprint that
starts with them, plus some random padding so even the size of the answer says nothing, and your machine compares them
locally. **We can't see what you check**, and we don't store or log it either.

It's one request for the address and one for each parent domain it needs to compare (it stops at the first listed
one), so it can count as a few link checks instead of one.

## Development

```sh
python3 -m unittest discover -s tests                                  # unit tests against a local mock
PRIVATIZE_INTEGRATION=1 python3 -m unittest tests.test_integration     # against http://localhost:8917, demo key
```

## Licence

MIT. Copyright 2026 The Okay Company. The data the API answers with has its own licences, listed in every answer's
`sources`.
