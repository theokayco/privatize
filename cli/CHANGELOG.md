# Changelog

All notable changes to the Privatize CLI. Dates are UTC.

## 1.3.0

- New: Pro in the Privatize iPhone app includes CLI Pro. `privatize login` shows a QR code: scan it with your phone's
  camera, check the code and tap Connect in the app. No account or email needed. You can also type the code in the app,
  under Pro → Use Pro on your computer.
  - The app sends Apple's proof of your plan, nothing about you. The computer gets CLI Pro until your plan ends, and
    renewals carry on by themselves. Disconnect a computer in the app at any time.
  - With the QR code showing, the browser no longer opens by itself. The link for signing in with your email is
    printed below it, as before.
- CLI Pro bought here costs the same as Pro in the app: $4.99 a month or $45.99 a year.
- The install script says when it skipped the signature check because cosign isn't installed. It still checks the
  download's checksum.

## 1.2.0

- New: `privatize login` signs you in with your browser. Check that the page shows the same code as your terminal and
  choose Approve; there's nothing to copy or paste. For CLI Pro and API customers. The free commands still need no
  account.
  - Each computer gets a key of its own. Your dashboard lists them and can disconnect one without touching the others.
  - On a server with no browser, open the link on your phone.
  - It says whether it's a Mac, a Linux computer or a Windows PC, never the computer's name. You can type a name.
  - `privatize logout` disconnects this computer.
  - Licence keys still work: `privatize login <key>`, `login -` and `login --email`.
- `check` and `company` work after signing in without CLI Pro too, within your free allowance. A signed-in computer never
  spends your credit; use `PRIVATIZE_API_KEY` for that.
- `upgrade` buys CLI Pro for the account this computer is signed in to, and every computer on it gets CLI Pro at once.
  It also works when CLI Pro has ended, without `--force`.

## 1.1.0

- New: `privatize live`, a full-screen view of the companies this computer tries to reach, as it happens: how many
  tracking requests, to whom, the last minute as a graph, and each address. Free, on macOS and Linux.
  - It only watches. Nothing is blocked, saved or sent.
  - It reads address lookups with the system's own `tcpdump`, which needs an administrator, so `sudo` asks for your
    password. The rest of privatize runs as you. Lookups an app encrypts itself (DNS over HTTPS) can't be seen.
  - `privatize live /var/log/pihole/pihole.log` follows a DNS log instead, for a whole home.
  - `privatize live --demo` plays made-up traffic.

## 1.0.1

First release. (The 1.0.0 tag has no downloads: its build stopped at signing, and the fix needed a new tag.)

- Free and offline, no account: `who`, `scan`, `report` (HTML and CSV), `audit`, `company`, `version`,
  `update-data`, and `watch` with company names and the built-in scam list.
- Reads Pi-hole and dnsmasq logs (including router syslog and OpenWrt logread), AdGuard Home's querylog.json,
  BIND query logs, Unbound logs, Pi-hole CSV exports, plain lists of names and any text; .gz logs open too.
- `audit` reads npm (package.json, package-lock.json, yarn.lock, pnpm-lock.yaml), CocoaPods (Podfile,
  Podfile.lock), Swift Package Manager (Package.resolved v1–v3, Package.swift), Gradle (build.gradle,
  build.gradle.kts, libs.versions.toml), Python (requirements.txt, pyproject.toml, Pipfile) and Flutter
  (pubspec.yaml), plus addresses in source and HTML, with hints for Apple's App Privacy label and Google Play's
  Data safety form. `--fail-on data_collectors` for CI.
- CLI Pro: `check` (private hash-prefix link checks, or `--plain`), `sync` for Pi-hole and AdGuard Home,
  scam-feed alerts in `watch`, live company profiles, `upgrade`, `login`, `logout`, `status`.
- The lookup is a port of lists/lib/lookup.mjs and gives the same answers (checked against 436 golden answers).
- Standard library only. Builds for macOS, Linux and Windows on amd64 and arm64.
