# Changelog

All notable changes to the Privatize CLI. Dates are UTC.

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
