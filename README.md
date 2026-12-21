# Privatize

**Find and block data collectors.**

[![Lists build](https://github.com/theokayco/privatize/actions/workflows/build.yml/badge.svg)](https://github.com/theokayco/privatize/actions/workflows/build.yml)
[![Code: MIT](https://img.shields.io/badge/code-MIT-1d1d1f)](LICENSE)
[![Company map: CC BY-SA 4.0](https://img.shields.io/badge/company%20map-CC%20BY--SA%204.0-1d1d1f)](lists/LICENSE-DATA.md)
[![Signed lists](https://img.shields.io/badge/lists-signed%20Ed25519-1d1d1f)](lists/README.md#check-the-signature)

[Privatize](https://privatize.app) shows which companies your phone, your Mac and your apps talk to, and stops the
data collectors among them. This repository holds its open parts: the data, and the tools to use it anywhere, in a
Pi-hole log, in a pull request or in your own app. Made by The Okay Company.

| Folder | What it is | Licence |
|---|---|---|
| [`lists/`](lists) | The company map (which company is behind an address), the SDK map, the block lists and a signed offline snapshot | Code MIT; data CC BY-SA 4.0, CC BY 3.0, Unlicense |
| [`cli/`](cli) | `privatize live` shows who your computer talks to; `privatize scan pihole.log` names the companies in a DNS log. Offline, free, no account | MIT |
| [`libraries/`](libraries) | Small clients for JavaScript, Python, Go, Swift and Kotlin, with offline lookups | MIT |
| [`mcp/`](mcp) | An MCP server, so AI assistants can name the company behind an address | MIT |
| [`npx/`](npx) | `npx @privatize/cli audit`: lists the tracking SDKs and data collectors in a project | MIT |
| [`openapi/`](openapi) | The API's OpenAPI 3.1 description and a Bruno collection | MIT |
| [`transparency/`](transparency) | Every network call the apps make and why, how to check it yourself, the privacy policy's history | CC BY 4.0 |

`platform.json` holds the host names, package names and prices that every part reads.

## Get started

```sh
cd cli && make build && ./bin/privatize scan testdata/samples/pihole.log
```

## Take part

- **Found a company credited wrongly?** [Report it](https://github.com/theokayco/privatize/issues/new?template=wrong-company.yml).
  It's the most useful thing you can do. Missing one? [Suggest it](https://github.com/theokayco/privatize/issues/new?template=new-company.yml).
- **Want to help with code or data?** Start with a [good first issue](https://github.com/theokayco/privatize/labels/good%20first%20issue)
  and read [CONTRIBUTING](https://github.com/theokayco/.github/blob/main/CONTRIBUTING.md).
- **Questions and ideas:** [Discussions](https://github.com/theokayco/privatize/discussions).
- **Security problems:** never a public issue. See the [security policy](https://github.com/theokayco/privatize/security/policy).

Docs: [developer.privatize.net](https://developer.privatize.net) · App help: [privatize.app/support](https://privatize.app/support/)

## Checking the lists

Every list build is signed. The public key and how to check a download are in
[lists/README.md](lists/README.md#check-the-signature).

## Licence

Code is MIT (see `LICENSE` and each folder's own `LICENSE`). The data keeps its sources' licences, listed in
[lists/LICENSE-DATA.md](lists/LICENSE-DATA.md).
