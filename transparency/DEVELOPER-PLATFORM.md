# The developer platform: what it stores, and what it never stores

The Privatize API at `api.privatize.net` lets developers look up which company is behind an address and check links
against the scam feed. The developer site is [developer.privatize.net](https://developer.privatize.net). The phone
apps don't use the API.

The rule the server is built around: **count requests, never keep what was asked.**

## What it never stores

- **The hosts you look up, the links you check, or the answers.** They're used to answer your request and then
  forgotten. They're not written to the database, not written to logs, and not sent to Stripe.
- **Your IP address.** Not in the database, not in logs.
- **Your API keys themselves.** Only a SHA-256 hash, the first 16 characters and the last 4, so the dashboard can tell
  your keys apart.

Two features help you keep even the question to yourself:

- **Private link checks.** `GET /v1/check/range/{5 hex}`: your code hashes the link's host with SHA-256 and sends
  only the first 5 characters of the hash. The server sends back every listed entry that starts with them, and your
  code compares on your side. With `Privatize-Padding: true` the answer is padded so its size gives nothing away.
- **The offline snapshot.** `GET /v1/snapshot` (and the free CLI) gives you the whole company map and lists to look
  up on your own machine. Nothing leaves it.

## What it stores

| What | Why | How long |
|---|---|---|
| **Your account**: email address, when it was made, your settings (alerts, spend cap, auto top-up) | Sign-in links, alerts, receipts | Until you ask us to delete the account |
| **Keys**: a hash of each key, its first 16 and last 4 characters, its name, test or live, secret or publishable, the websites a publishable key may be used from, when it was made, the **day** it was last used, and when and why it was revoked | To check a key, and to show you your keys | Until you delete the account |
| **Connected computers**: for each computer signed in with `privatize login`, a key of its own (kept like any other key) and a name: "Mac", "Linux computer" or "Windows PC", or whatever you type instead. The computer's real name is never sent | To show you your computers and let you disconnect one | Until you delete the account; the name goes when you disconnect the computer |
| **Sign-ins waiting for your approval**: a hash of the code in your terminal, a hash of the terminal's own secret, that name, and which account approved it | So the right terminal gets its key, once | Deleted within about two hours of expiring (15 minutes) |
| **Daily counts**: per account, per day and per mode, how many lookups and link checks, and what they cost | Your usage page and your bill | 24 months, then deleted |
| **Hourly totals for Stripe**: per account and hour, how many paid lookups and link checks | Stripe's usage-based billing | Until sent to Stripe; the rows then stay with the daily counts |
| **Payments**: Stripe's ids for the payment, the amount, refunds, when credit runs out | Credit, refunds, tax records | As long as tax law requires (usually 7 years) |
| **Sign-in links and sessions**: a hash of each one-time link (15 minutes) and of each session (30 days) | Sign-in with no password | Until they expire; you can sign out to end a session |
| **CLI Pro**: whether your licence is active and until when; a short claim code used once to hand a new key to the CLI, then cleared | CLI Pro | Until you delete the account |
| **Idempotency keys**: the key you sent and a fingerprint of the request. For lookups, only the fingerprint and the count, never the domains or answers | So a retry isn't charged twice | 24 hours |
| **Alerts sent**: which alert went out which month (for example "80% of the free amount") | So each alert is sent once | 24 months |
| **Free programs** (open source, nonprofits, students): for open source, the repository and the verification code; for nonprofits, the name, registration number, country and registry link you gave; for students, only the school's domain (for example `example.edu`) and the date, never your school email or any ID document | To give a larger free amount to those programs, re-checked yearly | While the program is active, then 12 months |

## Rate limits without keeping IP addresses

- **The demo key** (`pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01`, 10 requests a minute) is limited per
  caller. The server counts with a salted hash of the IP address, held in memory for one minute and never written down.
- **Sign-in and key recovery emails** are limited per email address, counted under a hash of the address for 10
  minutes (sign-in) or an hour (recovery), in memory.
- **CLI Pro checkout** and **signing in from the command line** are limited the same way as the demo key, for 10 minutes.

## Logs

The API runs on Cloudflare Workers. Workers logs and Logpush are **off** for it, because a request URL like
`/v1/domain/graph.facebook.com` would carry the host. The code itself never logs a URL, a body or an address: when
something goes wrong it logs only a random request id and the error. The hourly billing job logs totals (how many
accounts were metered), nothing per request.

Cloudflare, as the network in front of the API, protects it from attacks and may process IP addresses briefly to do
that, under its own policies. We don't receive or export those.

## Who else is involved

| Company | What they do for us | What they get |
|---|---|---|
| **Cloudflare** | Runs the API, its database (D1) and storage (KV) | Everything passes through their network to reach the API. Logs are off. |
| **Email provider** (named here before launch) | Sends sign-in links, alerts, receipts and CLI keys | Your email address and the message |
| **Stripe** | Takes payments for credit and CLI Pro, holds card details, sends receipts, runs the customer portal for invoices | Your email, payment details (entered on Stripe's page, never ours), and hourly paid-usage totals. **Never what you looked up.** |
| **GitHub** | Checks a public repository for the open-source program; tells us about Privatize keys found in public code, so we can revoke them | The repository name. For leaked keys, GitHub sends us the key; we revoke it and email its owner. |

We don't use analytics, advertising or tracking on the developer site, and the sign-in emails have no tracking pixels
or tracked links.

## Leaked keys

If GitHub finds a live Privatize key in public code, it tells our API through GitHub's secret scanning program. The
API checks GitHub's signature, revokes the key at once, and emails the account's owner where it was found. Test keys
and the demo key are left alone.

## Deleting your account

Write to developers@privatize.net from the account's email address. We delete the account, its keys, counts,
alerts and program details within 30 days, refund unused credit, and keep only payment records the law requires.

## Changes

This page changes when the server changes what it stores. The history is in this repository's commits.

- **2026-12-21**: connected computers (`privatize login` in the browser).
- **2026-12-20**: first version, before launch.
