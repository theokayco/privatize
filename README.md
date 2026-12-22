<div align="center">

# Privatize

**Privatize your data. See and block the data collectors your devices connect to.**

[![Latest release](https://img.shields.io/github/v/release/theokayco/privatize?sort=semver&label=release&color=1d1d1f)](https://github.com/theokayco/privatize/releases/latest)
[![Lists build](https://github.com/theokayco/privatize/actions/workflows/build.yml/badge.svg)](https://github.com/theokayco/privatize/actions/workflows/build.yml)
[![npm](https://img.shields.io/npm/v/@privatize/api?label=npm&color=1d1d1f)](https://www.npmjs.com/package/@privatize/api)
[![PyPI](https://img.shields.io/pypi/v/privatize-api?label=pypi&color=1d1d1f)](https://pypi.org/project/privatize-api/)
[![Code: MIT](https://img.shields.io/badge/code-MIT-1d1d1f)](LICENSE)
[![Signed releases](https://img.shields.io/badge/releases-signed-1d1d1f)](#why-you-can-trust-it)

[Install](#install) · [Try it](#try-it) · [What's here](#whats-in-this-repository) · [Take part](#take-part) · [privatize.net](https://privatize.net)

</div>

<p align="center"><img src="cli/docs/live.svg" alt="privatize live: a running count of tracking requests, a graph of the last minute, the data collectors ranked by how often they were asked for, and each address as it happens" width="100%"></p>
<p align="center"><sub>The real <code>privatize live</code> screen, playing made-up traffic.</sub></p>

[Privatize](https://privatize.app) shows which companies your phone, your Mac and your apps connect to, and stops the
data collectors among them. This repository holds its open parts: the company map and block lists, and the tools to
use them anywhere: in your terminal, in a Pi-hole log, in a pull request or in your own app. Made by
The Okay Company.

## Install

```sh
brew install theokayco/tap/privatize
```

No Homebrew, or on Linux:

```sh
curl -fsSLO https://privatize.net/install.sh && sh install.sh
```

The script checks the download's signature and checksum before it installs anything. Windows downloads, Go and the
other ways are on [privatize.net/install](https://privatize.net/install). It's free, it works offline, and it needs
no account.

## Try it

**Ask about an address.** Which company is behind it, what it does, and whether it collects data.

```sh
privatize who graph.facebook.com app-measurement.com googleads.g.doubleclick.net api.stripe.com
```

<img src="cli/docs/who.svg" alt="privatize who: graph.facebook.com is Meta, app-measurement.com is Google Analytics and googleads.g.doubleclick.net is Google Ads, all data collectors; api.stripe.com is Stripe, a service, not a data collector" width="100%">

**Read a Pi-hole or AdGuard Home log.** Every company your devices contacted, ranked, and which device asked.

```sh
privatize scan --top 8 /var/log/pihole/pihole.log
```

<img src="cli/docs/scan.svg" alt="privatize scan: 3,498 tracking requests to 27 data collectors, led by Google Analytics, roku.com and Meta, then a table by device" width="100%">

<sub>From the sample log in <a href="cli/testdata/samples">cli/testdata/samples</a>.</sub>

**Watch your computer live** on a Mac or Linux, as in the picture at the top:

```sh
privatize live
```

It asks for your password so it can see address lookups, which only an administrator can. It only watches: nothing is
blocked, saved or sent. More commands, such as `report` for a page to share with your household and `audit` for the
tracking code in a project, are in the [command line docs](cli#readme).

## What's in this repository

| Folder | What it is | Licence |
|---|---|---|
| [`lists/`](lists) | The company map (which company is behind an address), the SDK map, the block lists and a signed offline snapshot | Code MIT; data CC BY-SA 4.0, CC BY 3.0, Unlicense |
| [`cli/`](cli) | The `privatize` command line: `live`, `block`, `who`, `scan`, `report`, `audit` and more. Offline, free, no account | MIT; its block list of addresses under data-collector domains is from 1Hosts, MPL-2.0 |
| [`libraries/`](libraries) | Small clients for JavaScript, Python, Go, Swift and Kotlin, with offline lookups | MIT |
| [`mcp/`](mcp) | An MCP server, so AI assistants can name the company behind an address | MIT |
| [`npx/`](npx) | `npx @privatize/cli audit`: lists the tracking SDKs and data collectors in a project | MIT |
| [`openapi/`](openapi) | The API's OpenAPI 3.1 description and a Bruno collection | MIT |
| [`transparency/`](transparency) | Every network call the apps make and why, how to check it yourself, the privacy policy's history | CC BY 4.0 |

`platform.json` holds the host names, package names and prices that every part reads. The API itself is documented at
[developer.privatize.net](https://developer.privatize.net).

## Why you can trust it

- **It stays on your computer.** The command line names companies from a list built into it. What it sees is never
  saved or sent.
- **Every download is signed.** Each release's `checksums.txt` is signed with Sigstore by the GitHub build that made
  it, and every archive comes with an SBOM. The lists are signed too.
  [How to check a release](cli#readme) · [How to check the lists](lists/README.md#check-the-signature)
- **Nothing is hidden.** Every network call our apps make, and why, is written down in [`transparency/`](transparency).

## Take part

- **Found a company credited wrongly?** [Report it](https://github.com/theokayco/privatize/issues/new?template=wrong-company.yml).
  It's the most useful thing you can do. Missing one? [Suggest it](https://github.com/theokayco/privatize/issues/new?template=new-company.yml).
- **Want to help with code or data?** Start with a [good first issue](https://github.com/theokayco/privatize/labels/good%20first%20issue)
  and read [CONTRIBUTING](https://github.com/theokayco/.github/blob/main/CONTRIBUTING.md).
- **Questions and ideas:** [Discussions](https://github.com/theokayco/privatize/discussions).
- **Security problems:** never a public issue. See the [security policy](https://github.com/theokayco/privatize/security/policy).

## Licence

Code is MIT (see `LICENSE` and each folder's own `LICENSE`). The data keeps its sources' licences, listed in
[lists/LICENSE-DATA.md](lists/LICENSE-DATA.md). The CLI's `internal/data/subdomains.txt.gz` comes from
[1Hosts](https://github.com/badmojr/1Hosts) Lite by badmojr and stays under MPL-2.0.

<p align="center"><sub><a href="https://privatize.app">privatize.app</a> · <a href="https://privatize.net">privatize.net</a> · <a href="https://developer.privatize.net">developer.privatize.net</a> · © 2026 The Okay Company™</sub></p>
