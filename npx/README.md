# privatize

**Name the companies your project talks to.** One command, offline, no account:

```sh
npx @privatize/cli audit
```

It reads your dependency files for tracking SDKs Privatize knows (package.json and lockfiles, Podfile and
Podfile.lock, Package.swift and Package.resolved, build.gradle(.kts) and libs.versions.toml, requirements.txt,
pyproject.toml, Pipfile, pubspec.yaml) and your source for addresses of data collectors (`https://connect.facebook.net/…`), and
prints a calm report: each company, what kind of service it is, where it comes in (`file:line`) and what services like
it typically collect. It ends with hints for Apple's App Privacy label and Google Play's Data safety form.

```
Privatize audit · .
Read 2 files. Checked offline, lists 2026-12-14.

2 data collectors

  AppsFlyer · Ad tracking · medium risk
    AppsFlyer SDK
    Where: package.json:9
    Services like it typically collect: Your advertising ID, if you allowed tracking; IP address; …

  Google Analytics (Google) · App analytics · medium risk
    Google Analytics for Firebase
    Where: package.json:11
    …

Apple App Privacy label (hints)
  Data types: Device ID, Advertising Data, Purchase History, Product Interaction, Other Usage Data
  Purposes: Third-Party Advertising, Analytics
  Used to track people: likely yes, so the app may need to ask with App Tracking Transparency

Google Play Data safety (hints)
  Data types: Device or other IDs, App interactions, Purchase history
  Purposes: Advertising or marketing, Analytics
  Shared with other companies: likely yes
```

The hints come from kinds of service, not from your code paths. They are a starting point, not legal advice.

## Commands

```sh
npx @privatize/cli audit [dir]                 # the report
npx @privatize/cli audit --json                # JSON, with list_version, updated_at and sources
npx @privatize/cli audit --fail-on data-collectors   # exit 1 if any are found (CI); also: high-risk
npx @privatize/cli audit --ignore "docs/**"    # skip paths (repeatable)
npx @privatize/cli who graph.facebook.com app.appsflyer.com   # who is behind an address
npx @privatize/cli --version                   # version and list version
```

Exit codes: 0 done, 1 `--fail-on` matched, 2 wrong usage.

Docs and lockfiles aren't read for addresses (a README that mentions an address isn't adding one). Folders such as
`node_modules`, `Pods`, `build` and `dist` are skipped.

## Free

`privatize audit` is free, and works fully offline: the lists ship inside the package. It stays free for public
repositories. For pull requests there is the free GitHub Action `theokayco/scan-action`, which uses the same
detection.

## The full CLI

This package is the quick npx edition. The full Privatize CLI (Go, single binary) adds `scan`, `report`, `check`,
`sync` and `watch`:

```sh
brew install theokayco/tap/privatize
```

Or download it for macOS, Linux or Windows from the
[release page](https://github.com/theokayco/privatize/releases/latest), or
`go install github.com/theokayco/privatize/cli/cmd/privatize@latest`.

## Development

```sh
npm run sync-lists    # copy lookup.mjs, the snapshot and sdks.json from ../lists (kept if ../lists isn't there)
npm run sync-config   # rewrite lib/hosts.mjs from ../platform.json
npm test              # fixture projects: Expo/React Native, iOS Podfile, Android build.gradle, a clean project
```

`lib/audit.mjs` is the detection core. The scan action keeps a copy (`scan-action/tools/sync.mjs`), so each
package stands alone. `package.json` has `"private": true` so nothing is published by accident; note that the npm
name `privatize` currently belongs to an unrelated package.

## Dependencies

None.

## Licence

Code: MIT, Copyright 2026 The Okay Company. Data: company map and SDK map CC BY-SA 4.0; lists from AdAway
(CC BY 3.0) and ShadowWhisperer (Unlicense). Every JSON answer carries `sources`.
