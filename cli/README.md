# Privatize CLI

**Find data collectors in your network, apps and links.**

`privatize` reads the DNS logs from your Pi-hole, AdGuard Home or router and tells you, in plain words, which
companies your devices keep trying to reach: who they are, what kind of service each is, and what such services
typically collect. It also checks app and web projects for tracking SDKs before they ship.

The core is free, needs no account and works fully offline: the company map and lists are built into the binary.
One file for macOS, Linux and Windows. No dependencies beyond Go's standard library.

## Quick start (under a minute)

```sh
# 1. Install (macOS and Linux; or download below, or: go install github.com/theokayco/privatize/cli/cmd/privatize@latest)
brew install theokayco/tap/privatize

# 2. Open the menu: watch live, block, check a link, sign in
privatize

# Or use the commands directly. Ask about an address:
privatize who graph.facebook.com

# 3. Read your Pi-hole log
privatize scan /var/log/pihole/pihole.log

# 4. Watch this computer live (macOS and Linux; it asks for your password)
privatize live

# 5. Make a page to share with your household
privatize report /var/log/pihole/pihole.log --html report.html
```

**Downloads** for macOS, Linux and Windows (Intel and Arm) are on the
[release page](https://github.com/theokayco/privatize/releases/latest): one file each, no dependencies. `checksums.txt`
is signed with Sigstore by the release workflow, and each archive has an SBOM. To check a download:

```sh
shasum -a 256 -c checksums.txt --ignore-missing
cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp '^https://github.com/theokayco/privatize/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com checksums.txt
```

The macOS download isn't notarized by Apple yet: opened from a browser, it shows Gatekeeper's warning. Homebrew and
`go install` (Go 1.27 or newer) are unaffected. To build from this folder: `make build`.

## What it looks like

These outputs are real: `testdata/samples/pihole.log` is one made-up day of a household with a phone, a tablet,
a TV and a laptop.

```text
$ privatize who graph.facebook.com ad.doubleclick.net api.stripe.com captive.apple.com example.org
  Address             Company              What it is      Risk  Verdict
  graph.facebook.com  Meta                 Social network  high  data collector
  ad.doubleclick.net  Google Ads (Google)  Ad network      high  data collector
  api.stripe.com      Stripe               Service         —     service, not a data collector
  captive.apple.com   —                    —               —     protected: never reported
  example.org         —                    —               —     not on our lists

List 2026-12-21 (built in) · read offline, nothing was sent.
```

```text
$ privatize scan testdata/samples/pihole.log --top 8
The companies your devices contacted.

pihole.log (Pi-hole log) · 20 Dec 2026, 00:00 – 23:59 · 4 devices

3,498 tracking requests to 27 data collectors
That's 56% of 6,200 lookups.

  #  Company           What it is      Risk    Requests  Share  Devices  Top addresses
  1  Google Analytics  App analytics   medium       566    16%        3  app-measurement.com, firebaselogging-pa.googleapis.com,…
  2  roku.com          Data collector  —            492    14%        1  logs.roku.com, scribe.logs.roku.com, cooper.logs.roku.c…
  3  Meta              Social network  high         418    12%        2  graph.facebook.com, graph.instagram.com, connect.facebo…
  4  TikTok            Social network  high         340    10%        1  analytics.tiktok.com, log.byteoversea.com, mon.byteover…
  5  Google Ads        Ad network      high         316     9%        3  googleads.g.doubleclick.net, pagead2.googlesyndication.…
  6  AppsFlyer         Ad tracking     medium       187     5%        2  t.appsflyer.com, inapps.appsflyer.com, launches.appsfly…
  7  AppLovin          Ad network      high         175     5%        1  ms.applovin.com, applovin.com, rt.applovin.com
  8  Amazon Ads        Ad network      high         127     4%        3  aax.amazon-adsystem.com, c.amazon-adsystem.com
  Showing the top 8 of 27. Use --top 0 for all.

By device
  Device        Lookups  Tracking requests  Most often
  192.168.1.20    2,600              1,486  Meta (368), TikTok (340), Google Analytics (286)
  192.168.1.40    1,400                985  roku.com (492), samsungacr.com (123), samsungads.com (119)
  192.168.1.31    1,500                621  Google Analytics (232), Google Ads (144), Meta (50)
  192.168.1.25      700                406  AppLovin (175), Unity Ads (75), Google Analytics (48)

List 2026-12-21 (built in) · read offline, nothing was sent.
```

A name like `roku.com` with the role "Data collector" means the address is on a data-collector list but the
company map doesn't have a profile for it yet.

The HTML report from the same log is `testdata/samples/report.html`: white cards on a light page, the ranking,
what each kind of service typically collects, a section per device, and the list version and sources at the foot.
It's one self-contained file (inline styles, no fonts, scripts or images from anywhere), so it opens offline and
can be mailed as is.

```text
$ privatize audit ./my-flutter-app
Audit of ./my-flutter-app
1 dependency file and 0 source files read

Tracking SDKs
  AppsFlyer SDK → AppsFlyer · Ad tracking · medium risk
      in pubspec.yaml (appsflyer_sdk)
      Apple label: Device ID, Advertising Data, Purchase History, Product Interaction — Third-Party Advertising, Analytics · used to track
      Google Play: Device or other IDs, App interactions, Purchase history — Advertising or marketing, Analytics · shared
  Meta (Facebook) SDK → Meta · Social network · high risk
      in pubspec.yaml (facebook_app_events)
      Apple label: Device ID, Advertising Data, Product Interaction, Coarse Location — Third-Party Advertising, Analytics · used to track
      Google Play: Device or other IDs, App interactions, Approximate location — Advertising or marketing, Analytics · shared

For Apple's App Privacy label
  Data types:     Advertising Data, Coarse Location, Device ID, Product Interaction, Purchase History
  Purposes:       Analytics, Third-Party Advertising
  Used to track:  likely yes

For Google Play's Data safety form
  Data types:     App interactions, Approximate location, Device or other IDs, Purchase history
  Purposes:       Advertising or marketing, Analytics
  Shared:         likely yes

2 data collectors found.
Hints, not legal advice: check what each SDK actually collects in your app and how you configured it.
List 2026-12-21 · read offline, nothing was sent.
```

## Commands

`privatize` on its own, in a terminal, opens a menu for the everyday things; every item runs one of the commands
below. Every command takes `--help`. Most take `--json` for output a program can read. Flags can go before or after
file names.

In Apple's Terminal the menu's artwork is a small font, `~/Library/Fonts/Privatize Art.ttf`, added the first time the
menu opens. `PRIVATIZE_NO_ART=1` does without it, and deleting the file removes it.

### Free, offline, no account

| Command | What it does |
|---|---|
| `privatize who <address\|link>...` | Names the company behind each address (`privatize facebook.com` works too): company, parent, what it is, risk, and whether it's a data collector, a service, protected or not listed. Reads standard input when no addresses are given. |
| `privatize scan <log>...` | Reads DNS logs and ranks the data collectors by tracking requests, with role, risk, top addresses and devices. `--since 24h\|7d\|2026-12-20`, `--top N` (0 for all), `--device 192.168.1.20`, `--format`. |
| `privatize live [log]` | A full-screen view of the companies this computer tries to reach, as it happens (macOS and Linux). Nothing is sent anywhere. With blocking off it only watches. With blocking on it shows what's blocked and what still gets through, blocks what gets through right away, and finds data collectors hiding under a site's own address (a CNAME that leads to one) and blocks those too; addresses that only look like tracking are marked, and `b` blocks them. It carries on from today's numbers when the counter or blocking is on; otherwise it runs the system's `tcpdump` through `sudo`, which asks for your password, and counts while it's open. Give a DNS log to follow a whole home instead, or `--demo` for made-up traffic. Arrow keys look closer at a company, `p` pauses, `q` quits. |
| `privatize count on \| off \| status` | Keeps counting while privatize is closed (macOS and Linux), so the menu and live show real totals. A small service that runs `tcpdump` for address lookups (DNS, port 53) and nothing else. It changes nothing, keeps totals and the names of data collectors, never the sites you visit, and sends nothing. `off` removes it and what it kept. |
| `privatize report <log>... --html out.html \| --csv out.csv` | The same as a self-contained HTML page and/or CSV. |
| `privatize audit [folder]` | Tracking SDKs and data-collector addresses in an app or web project, with App Privacy label and Data safety hints. `--fail-on data_collectors\|high` exits 1 for CI. |
| `privatize company [id\|name]` | With no name, lists every company in the map. With one (`facebook` and `google` work too), what a company does, what such services typically collect, its addresses and SDKs. Uses the API with CLI Pro or an API key, otherwise the built-in map (`--offline`). |
| `privatize watch <log>` | Follows a log like `tail -F` and says the first time a new data collector appears; `--notify` for a desktop notification. Flags addresses on the built-in scam list. |
| `privatize update [--check]` | Gets the newest version from the releases on GitHub, checks it against the release's checksum (and its signature, when `cosign` is installed), tries it, then replaces this one. A Homebrew copy is updated through Homebrew. Only when you run it: privatize never looks for updates by itself. |
| `privatize completion zsh\|bash\|fish` | Finishes commands, options and company names with Tab. `privatize completion --help` says which line to add to your shell. |
| `privatize version` | The CLI's version and the data's `list_version` and `updated_at`. |
| `privatize update-data` | Downloads the newest snapshot (one plain download, no key). Later runs use whichever is newer: built in or downloaded. |
| `privatize block on\|off\|update\|add` | Blocks data collectors on the whole computer, for every app and browser. Asks for your password at a terminal; in a script, run it with `sudo`. On a Mac and on Linux it works the way the Privatize app does: it starts the Privatize filter, a small service on the computer that the system sends its address lookups to. The filter answers data collectors (and, with CLI Pro, scam sites) itself with 0.0.0.0 and passes every other lookup on to your network's own DNS server, unchanged. It blocks whole domains, so `taboola.com` covers every address under it, its lists can be any size without slowing lookups down, and it catches data collectors hiding under a site's own address. If it stops, the system starts it again; if it keeps stopping, it puts lookups back by itself and the compact list in the hosts file takes over. `off` puts everything back as it was. `privatize block` shows today's counts, and `block add <address>` adds one. On Linux the filter needs systemd-resolved. `--no-filter` (and Windows, in Terminal opened as administrator) uses the hosts file instead: the compact list of 40,000 addresses on a Mac and Linux, the core list of about 3,100 on Windows, since a big hosts file slows the whole computer down. Protected addresses are never blocked. |

Logs `scan`, `live`, `report` and `watch` read: Pi-hole (`pihole.log`), dnsmasq and router syslog (also OpenWrt
`logread`), AdGuard Home (`querylog.json`), BIND query logs, Unbound (`log-queries: yes`), Pi-hole CSV exports
(any CSV with a domain column), plain one-name-per-line files, and any other text (names are picked out of it).
`.gz` files open directly. The format is detected; `--format` overrides it.

Dependency files `audit` reads: `package.json`, `package-lock.json`, `yarn.lock`, `pnpm-lock.yaml`, `Podfile`,
`Podfile.lock`, `Package.resolved` (v1, v2, v3), `Package.swift`, `build.gradle`, `build.gradle.kts`,
`gradle/libs.versions.toml`, `requirements*.txt`, `pyproject.toml`, `Pipfile`, `pubspec.yaml`. It skips
`node_modules`, `Pods`, build output and similar folders. "May include" marks a general package (such as
`firebase`) that only brings the SDK in if you use that part.

### CLI Pro

$4.99 a month or $45.99 a year, the same as Pro in the Privatize app. From the next app update, Pro in the app includes CLI Pro: run `privatize login` and approve it on your phone. The free commands stay free.

| Command | What it does |
|---|---|
| `privatize upgrade [--yearly] [--email you@example.com]` | Opens checkout in your browser (and prints the link). After you pay, open the link we email within 15 minutes; the CLI then saves your licence key, readable only by you. Unconfirmed purchases are refunded. Waits up to 30 minutes. |
| `privatize login [--no-browser]` | Connects this computer to your account: your browser opens, you check the code and choose Approve. The computer gets a key of its own, which your dashboard can disconnect. On a server, open the link on your phone. |
| `privatize login <key>` / `login -` / `login --email you@example.com` | Saves a licence key instead (`-` reads it from standard input, out of your shell history). `--email` sends a new licence key and the old one stops working; connected computers stay connected. |
| `privatize logout`, `privatize status` | Disconnect this computer and remove its key; show the account, when CLI Pro ends and the data version. |
| `privatize check <link>...` | Checks links against scam, phishing and malware lists. **We can't see what you check**: by default only the first 5 characters of a SHA-256 hash are sent, the answer is padded with decoys and compared on your computer. `--plain` sends the link instead. Exits 1 when a link is listed. |
| `privatize sync --pihole\|--adguard [--out file] [--every 1h]` | Writes the hourly scam feed as a Pi-hole list or AdGuard Home rules, prints how to add it as a local list and a cron, systemd, launchd or Task Scheduler line for hourly runs. Never needs root; writes only where `--out` points. |
| `privatize watch <log>` | With CLI Pro, also flags addresses from the hourly scam feed. |

`check` and `company` also work without CLI Pro, within your free allowance: run `privatize login`. A signed-in
computer never spends your credit. For that, or for automation, set `PRIVATIZE_API_KEY` to a
`pvz_live_sk_…` or `pvz_test_sk_…` key from the developer dashboard.

### Exit codes

| Code | Meaning |
|---|---|
| 0 | Done |
| 1 | Found something you asked to fail on: `check` found a listed link; `audit --fail-on` matched |
| 2 | Wrong usage |
| 3 | A file couldn't be read |
| 4 | Network or server problem |
| 5 | Needs CLI Pro or an API key, or the licence isn't active |

### Settings

| Setting | |
|---|---|
| `PRIVATIZE_API_KEY` | An API key to use instead of a CLI Pro licence |
| `PRIVATIZE_API_BASE` | Another API address (for example a local server) |
| `PRIVATIZE_CONFIG_DIR` | Where settings live (default: your user config folder + `privatize`) |
| `NO_COLOR`, `--no-color` | Plain output |

The key is kept in `config.json` in the settings folder with permissions `0600`.

## Offline and privacy guarantees

- `who`, `scan`, `live`, `report`, `audit`, `company --offline` and `watch` (without CLI Pro) make **no network requests**.
  Your logs, projects and lookups stay on your computer.
- `update-data` and `update` are plain downloads, only when you run them. They send nothing about you.
- `check` sends 5 characters of a hash per name by default, never the link. `--plain` sends the link; the API
  counts requests but doesn't store what was checked.
- `sync` and `watch` with CLI Pro download the scam feed. Nothing from your logs goes out.
- Every request carries `User-Agent: privatize-cli/<version> (<os>; <arch>)` and your key, nothing else.
- Errors from the API are shown with their title, detail and request id. `Retry-After` is respected.

## Development

```sh
make            # vet, test, build into bin/privatize
make cross      # builds for darwin, linux and windows (amd64 and arm64) into bin/
make data       # copy the newest lists/dist snapshot and sdks.json into internal/data (also: go generate ./internal/data)
make hosts      # regenerate internal/config/hosts.go from platform.json (the one place for host names)
make golden     # regenerate the parity answers from lists/lib/lookup.mjs (needs Node)
make sample     # regenerate the household sample log and its report
```

The lookup (`internal/lookup`) is a port of `lists/lib/lookup.mjs`; `go test ./internal/lookup` compares it with
436 answers from the JavaScript version, including internationalised names (punycode is implemented here, since
the standard library has none).

## Releasing

Releases are built by the **Release CLI** workflow (`.github/workflows/release-cli.yml`), started by hand with a
version tag and approved by a maintainer. GoReleaser (`.goreleaser.yaml`) builds the archives, `checksums.txt`, an
SBOM per archive and a Sigstore bundle for `checksums.txt` (cosign keyless, through GitHub's OIDC), and makes a draft
release that a person publishes. The Homebrew formula in
[theokayco/homebrew-tap](https://github.com/theokayco/homebrew-tap) is then updated from that `checksums.txt`.
Scoop and winget manifests are prepared but not uploaded yet, and macOS notarization waits for a Developer ID
certificate.

## Licences

- Code: MIT, Copyright 2026 The Okay Company. See `LICENSE`.
- Built-in data: company map and SDK map CC BY-SA 4.0 (Privatize); lists from AdAway (CC BY 3.0) and
  ShadowWhisperer/BlockLists (Unlicense). `privatize version --json` lists the sources.
- `block` also writes out the addresses under our data-collector domains one by one, since a hosts file blocks only
  exact addresses. Those come from [1Hosts](https://github.com/badmojr/1Hosts) Lite by badmojr, under MPL-2.0
  (`internal/data/subdomains.txt.gz`, made by `tools/subhosts`, keeps that licence).
- Files written by `sync` carry GPL-3.0, since the hourly feed includes HaGeZi's lists.

## Dependencies

None. Go standard library only.
