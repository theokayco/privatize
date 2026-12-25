# Data licences

## In short

| What | Files | Licence |
|---|---|---|
| Company map | `src/companies.json`, `src/roles.json`, `src/meta.json`, `dist/companies.json`, `dist/companies.csv` | [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/) |
| SDK map | `src/sdks.json`, `dist/sdks.json` | [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/) |
| Data collector lists | `dist/lists/data-collectors-exact.txt`, `dist/lists/data-collectors.txt` | [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/), because they include AdAway's hosts. The names our company map adds are shared there under the same licence |
| Scam, adult and gambling lists | `dist/lists/scam.txt`, `adult.txt`, `gambling.txt` | [Unlicense](https://unlicense.org/) (public domain), as ShadowWhisperer releases them |
| Offline snapshot | `dist/snapshot/privatize-snapshot.json.gz` | Each part keeps its own licence above |
| Manifest | `dist/manifest.json`, `manifest.sig` | [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) |

Not here: the hourly scam feed and the CLI Pro feed include HaGeZi's lists (GPL-3.0). They are served by the API,
never stored in this folder, and any file that carries them carries GPL-3.0 with it.

## How to give credit

When you use the company map or the SDK map, say where it came from and under what licence, and link back. For example:

> Company data: Privatize company map by The Okay Company, CC BY-SA 4.0, https://github.com/theokayco/privatize/tree/main/lists

If you change the data, say so ("changed from …"). Under CC BY-SA 4.0, a changed copy you share must use the same
licence (or a compatible one).

For the data collector lists, credit AdAway too:

> Includes AdAway's default hosts (https://github.com/AdAway/adaway.github.io), CC BY 3.0.

In an app, a line in an About or Credits screen is enough. In a CSV or JSON you republish, keep the `sources` field
or the `#` header lines.
