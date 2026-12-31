# What Privatize sends, and why

[Privatize](https://privatize.app) stops data collectors on your iPhone, Mac and Android phone with a VPN that runs
on the device itself. There's no account, the activity log stays on your device, and the apps carry no analytics or
advertising code.

The apps aren't open source. This folder is how you can still check what they do on the network, without our code
and without trusting us.

| Read | What it tells you |
|---|---|
| [NETWORK.md](NETWORK.md) | Every connection the apps make: where, when, what's sent, what isn't, why, and how to turn it off. |
| [VERIFY.md](VERIFY.md) | How to check it yourself with a proxy or a packet capture, step by step, and how to check our list signatures. |
| [PRIVACY-HISTORY.md](PRIVACY-HISTORY.md) | Every version of the privacy policy, with what changed and when. |
| [DEVELOPER-PLATFORM.md](DEVELOPER-PLATFORM.md) | What the developer API stores, and what it never stores. |
| [SECURITY.md](SECURITY.md) | How to report a security problem, and what we promise in return. |

## In one breath

While Privatize is on, the apps send the lookups they don't block to the DNS service you chose (Cloudflare's
`1.1.1.1` unless you pick another), encrypted where the network allows. About once a week they check
`privatizeapp.com` for newer lists, which are signed so nobody can swap them. With Pro on iPhone or Android, they check
`threats.privatize.app` about once an hour for new scam sites. Feedback goes out only when you tap Send. That's all,
apart from optional features you switch on and Apple's and Google Play's own services, which
[NETWORK.md](NETWORK.md) lists one by one.

## What's open and what isn't

Open, in [github.com/theokayco/privatize](https://github.com/theokayco/privatize): the lists and company map, the
CLI, the libraries, the MCP server, the scan action, and this folder.

Closed: the apps, the VPN engine inside them, the job that builds the hourly scam feed, the World ranking server and
the developer API's server. We keep those closed because they're how the company pays for itself, and because a
published VPN engine is easy to copy into look-alike apps. This folder exists so that being closed doesn't mean
being unaccountable.

## Words we use

- **Data collectors** are companies that collect data about people.
- **Tracking requests** are a device's tries to reach them.

## Licence

The documents here are [CC BY 4.0](LICENSE). Quote them, translate them, check them.

Privatize™ and The Okay Company™ are trademarks of The Okay Company LLC.
