# Contributing to the company map

Thank you for helping. The map is only as good as its corrections, and most come from people who noticed something.

Read this once. It's short.

## The easiest way: open an issue

- [Wrong company](https://github.com/theokayco/privatize/issues/new?template=wrong-company.yml): a domain is
  credited to the wrong company, or to none.
- [New company](https://github.com/theokayco/privatize/issues/new?template=new-company.yml): a company isn't in
  the map yet.

A maintainer reads it. Once they label it **accepted**, a bot makes the change and opens a pull request for review.
You don't need to know JSON or git.

## The rules

1. **Evidence links are required.** Every new company and every moved domain needs at least one https link that
   shows who runs it: the company's own developer docs, a privacy policy that names the domain, a company registry,
   an acquisition announcement, a court or regulator's filing. Search results and "everyone knows" can't be checked.
2. **No guessing ownership.** If the evidence shows a domain is used by a company's SDK but not who runs it, say so
   in the issue and we'll look. A parent company is added only when a link shows it.
3. **Plain words.** Write for anyone. Say "data collectors" for companies that collect data about people and
   "tracking requests" for a device's tries to reach them.
4. **One company per pull request.** Small changes are quick to check and easy to undo.
5. **Describe the kind of service, not a verdict.** `role` and its `risk` rate the kind of service (an ad network,
   crash reporting). They are not a finding about one company. Don't add opinions about a company to the data.
6. **Services people rely on are named, not blocked.** Payments, maps and sign-in get `"data_collector": false`.
   The domains of a data collector (`true`) go on the block list, with everything under them, so give the narrowest
   one. If a company's own website is at the same domain, add it to `named_not_blocked` in `src/meta.json` and say why.

## Editing by hand

Fork the repository, edit `lists/src/companies.json`, and open a pull request.

```json
{
  "id": "example-metrics",
  "name": "Example Metrics",
  "parent": null,
  "role": "analytics",
  "data_collector": true,
  "list_category": "analytics",
  "domains": ["example-metrics.com", "events.example-metrics.io"],
  "sdks": [],
  "evidence": ["https://docs.example-metrics.com/sdk/endpoints"]
}
```

- `id`: lower-case words joined by `-`, unique, never renamed once published.
- `name`: the name the company uses for itself. `parent`: the owning company's name, or `null`.
- `role`: one of the keys in `src/roles.json` (`social`, `ads`, `exchange`, `broker`, `location`, `attribution`,
  `analytics`, `replay`, `messaging`, `measurement`, `crash`, `service`, `other`).
- `list_category`: `advertising` for `ads`, `exchange`, `social` and `broker`; `service` for `service`; otherwise `analytics`.
- `domains`: plain lower-case names, sorted. A domain may belong to only one company. Endings many owners share
  (`github.io`, `cloudfront.net`, see `src/meta.json`) can't belong to a company.
- `sdks`: leave empty; the build fills it from `src/sdks.json`.
- Keep the list sorted by `id`.

Adding an SDK: add an entry to `lists/src/sdks.json` with the company's `id` and the exact package names, with an
evidence link in the pull request (the package's own page).

Then run the checks:

```sh
cd lists
node tools/build.mjs      # validates the data and builds dist/
node --test test/*.test.mjs
```

Don't commit `dist/`: maintainers rebuild and sign it.

## Code

The lookup (`lib/lookup.mjs`) is shared by the API, the CLI and the libraries, so a change there must keep every
answer in `test/lookup.test.mjs` the same, or explain why it changes. Standard library only, please.

## Licence of your contribution

By sending a change you agree it's shared under this folder's licences: MIT for code, and the data licences in
[LICENSE-DATA.md](LICENSE-DATA.md) for data. Only send what you have the right to share: don't copy another
list or database into the map.

## Conduct

Be kind and specific. See the [Code of Conduct](CODE_OF_CONDUCT.md).
