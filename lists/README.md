# Privatize lists and company map

**Find and block data collectors.**

This folder holds the open data behind [Privatize](https://privatize.app), the developer API
([developer.privatize.net](https://developer.privatize.net)) and the free CLI: which company is behind an internet
address, what kind of service it is, which tracking SDKs each company makes, and the lists Privatize blocks.

It lives in [github.com/theokayco/privatize](https://github.com/theokayco/privatize) under `lists/`.

Two words we use everywhere:

- **Data collectors** are companies that collect data about people.
- **Tracking requests** are a device's tries to reach them.

## What's in it

| File | What it is | Licence |
|---|---|---|
| `src/companies.json` | The **company map**: each company, its parent, the kind of service it is, whether it is a data collector, and its domains. Edited by hand, by pull request. | CC BY-SA 4.0 (see [LICENSE-DATA.md](LICENSE-DATA.md)) |
| `src/roles.json` | Kinds of service (ad network, app analytics, crash reporting…), what services of that kind typically collect, and our risk rating of the kind (not of a company). | CC BY-SA 4.0 |
| `src/sdks.json` | The **SDK map**: tracking SDKs by package name for npm, CocoaPods, SwiftPM, Gradle, PyPI and pub, plus hints for Apple's privacy label and Google's Data safety form. | CC BY-SA 4.0 |
| `src/meta.json` | Endings many owners share (`github.io`, `co.uk`…), hosts never reported because devices rely on them, and data collectors named but left off the lists. | CC BY-SA 4.0 |
| `dist/companies.json`, `dist/companies.csv`, `dist/sdks.json` | The built company and SDK maps. | CC BY-SA 4.0 |
| `dist/lists/*.txt` | The lists: `data-collectors-exact`, `data-collectors`, `scam`, `adult`, `gambling`. One domain a line. | See below |
| `dist/snapshot/privatize-snapshot.json.gz` | The **offline snapshot**: everything a lookup needs in one gzip JSON file. | Both, see below |
| `dist/manifest.json` + `manifest.sig` | The **signed manifest**: every file's SHA-256 and size, signed with Ed25519. | CC BY 4.0 |
| `lib/lookup.mjs` | The lookup itself (normalise a host, walk its parents, find the owner). Every port must give the same answers. | MIT |
| `tools/build.mjs` | Builds `dist/` from `src/` and the published weekly lists. | MIT |
| `tools/apply-report.mjs` | Turns an accepted "wrong company" or "new company" report into an edit of `src/companies.json`. | MIT |

Every built file carries `list_version` (the date of the weekly lists), `updated_at` (when it was built) and
`sources` (where the data came from, with each source's licence). The lists carry them as `#` comment lines at the top.

### The lists

| List | Matches | Source | Licence |
|---|---|---|---|
| `data-collectors-exact.txt` | Exact hosts only | ShadowWhisperer, AdAway | CC BY 3.0 (it includes AdAway's hosts) |
| `data-collectors.txt` | Each domain and everything under it | ShadowWhisperer, AdAway, our company map | CC BY 3.0 |
| `scam.txt` | Each domain and everything under it | ShadowWhisperer | Unlicense |
| `adult.txt`, `gambling.txt` | Each domain and everything under it | ShadowWhisperer | Unlicense |

Use the two data collector lists together: a name is on one or the other. The build adds every data collector our
company map names that the source lists miss, such as the Meta Pixel (`facebook.net`). A few are named but left off on
purpose, because something people need is at the same address: `named_not_blocked` in `src/meta.json` lists them, each
with its reason.

Blocking `facebook.net` and `graph.facebook.com` can stop "Continue with Facebook" buttons on other sites and in other
apps. Allow those two if you need them.

## Credits

We build on other people's careful work. Thank you.

- **[ShadowWhisperer/BlockLists](https://github.com/ShadowWhisperer/BlockLists)**, released under the Unlicense
  (public domain). Data collectors, scam, adult and gambling lists.
- **[AdAway](https://github.com/AdAway/adaway.github.io)** default hosts, under
  [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/). Part of the data collector lists. Because of that, those
  two list files are shared under CC BY 3.0 too, with credit to AdAway.
- **[HaGeZi DNS blocklists](https://github.com/hagezi/dns-blocklists)**, under GPL-3.0. Used only by the API's hourly
  scam feed and the CLI Pro feed, which are served separately and carry GPL-3.0 with them. **No HaGeZi data is in
  this folder.**
- **[Phishing.Database](https://github.com/mitchellkrogza/Phishing.Database)** by Mitchell Krog and contributors,
  under MIT. Used by the hourly scam feed (not in this folder).

The company map, the kinds of service and the SDK map are our own work, with corrections from everyone who opens an
issue or a pull request.

## Build it

Node 20 or later. No dependencies.

```sh
cd lists
node tools/build.mjs                     # downloads the published weekly lists, checks their hashes, builds dist/
node tools/build.mjs --from ./my-lists   # or use lists you already have (blocklist*.txt and version.json)
node --test test/*.test.mjs                        # the lookup and report tests
```

The build stops with a plain message if the data has a problem: an id written wrongly, a domain claimed by two
companies, an unknown kind of service, an SDK pointing at a company that isn't there.

Signing is the maintainers' step: `PRIVATIZE_SIGNING_KEY=key.pem node tools/build.mjs`.

## Check the signature

`manifest.json` lists the SHA-256 of every file. `manifest.sig` is an Ed25519 signature of the exact bytes of
`manifest.json`, in base64. Check it with OpenSSL 3 or later (on a Mac, the built-in LibreSSL can't do Ed25519;
`brew install openssl` can):

```sh
cd lists/dist
# 1. The public key. Use the copy published here and on privatize.app, not the one inside manifest.json:
#    a key that travels with the file it signs proves nothing on its own.
cat > privatize-lists.pub.pem <<'KEY'
-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAlyKtgzNWVpcXIErugI8pIEA9WDwKB9zO7Buwcx4IM7g=
-----END PUBLIC KEY-----
KEY

# 2. The signature, from base64 to bytes.
base64 -d -i manifest.sig -o manifest.sig.bin      # Linux: base64 -d manifest.sig > manifest.sig.bin

# 3. Check it.
openssl pkeyutl -verify -pubin -inkey privatize-lists.pub.pem -rawin -in manifest.json -sigfile manifest.sig.bin
# → Signature Verified Successfully

# 4. Check each file against the manifest.
shasum -a 256 companies.json                         # compare with files["companies.json"].sha256
```

The manifest's `public_key` field (SubjectPublicKeyInfo, DER, base64) must equal the published key:
`MCowBQYDK2VwAyEAlyKtgzNWVpcXIErugI8pIEA9WDwKB9zO7Buwcx4IM7g=`.

The phone apps check their own weekly list downloads the same way, with their own keys; see
[transparency/NETWORK.md](../transparency/NETWORK.md#signed-lists).

## Formats

**`companies.json`**

```json
{
  "list_version": "2026-12-14",
  "map_version": "21e95084d135",
  "updated_at": "2026-12-20T14:51:02Z",
  "sources": [{ "name": "…", "url": "…", "license": "…", "used_for": ["…"] }],
  "license": "CC BY-SA 4.0",
  "roles": { "ads": { "label": "Ad network", "risk": "high", "does": "…", "collects": ["…"] } },
  "companies": [
    { "id": "meta", "name": "Meta", "parent": null, "role": "social", "data_collector": true,
      "list_category": "advertising", "domains": ["facebook.net", "graph.facebook.com"], "sdks": ["meta-sdk"],
      "evidence": ["https://…"] }
  ]
}
```

- `id`: lower-case words joined by `-`. Never changes once published.
- `domains`: plain lower-case names. A domain covers everything under it, unless a longer name is mapped too.
- `role`: a key of `roles`. `risk` rates the kind of service, not the company.
- `data_collector`: `false` for services people rely on (payments, maps, sign-in). They are named, never blocked. The domains of a `true` one go on the lists, apart from `named_not_blocked`.
- `evidence`: links that show who runs the domains. Required for new and changed entries.

**`sdks.json`**: `sdks[]` with `id`, `company` (an id in the company map), `name`, and package names per ecosystem
(`npm`, `cocoapods`, `swiftpm`, `gradle`, `pypi`, `pub`). A `_maybe` list (for example `npm_maybe`) holds packages
that only sometimes include tracking. Names match exactly, ignoring case.

**Lists**: one domain a line, `#` lines are comments. The header names `list_version`, `updated_at`, each source with
its licence, and the file's licence.

**Snapshot**: gzip JSON with `format`, `list_version`, `map_version`, `updated_at`, `sources`, `license`, `roles`,
`companies`, `lists` (the five lists by name), `shared_endings` and `protected`. `lib/lookup.mjs` `fromSnapshot()`
reads it.

## Help fix it

Something wrong? [Report a wrong company](https://github.com/theokayco/privatize/issues/new?template=wrong-company.yml)
or [add one](https://github.com/theokayco/privatize/issues/new?template=new-company.yml). Read
[CONTRIBUTING.md](CONTRIBUTING.md) first; it's short.

The issue forms and workflows in `.github/` move to the repository root's `.github/` when the monorepo is put
together. Their paths already assume that.

## Licences

- Code (`lib/`, `tools/`, `test/`): [MIT](LICENSE).
- Data: see [LICENSE-DATA.md](LICENSE-DATA.md).

Privatize™ and The Okay Company™ are trademarks of The Okay Company LLC. The licences cover the code and data, not
the names or logos.

## Dependencies

None at run time or build time beyond Node 20+. The workflows use only `git`, `node` and `gh`, which GitHub's runners
already have: no third-party actions.
