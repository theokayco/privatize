# Every network call the Privatize apps make

This page lists every connection the Privatize apps open on their own, on iPhone, Mac and Android: where it goes,
when, what it sends, what it doesn't, why, and how to turn it off.

We wrote it by reading the apps' source code, not from memory. It describes the **iPhone app 1.1.7** (build 365),
the **Mac app** built from the same code, and **Android 1.1.6** (build 120, from Google Play). We update this page with
each release that changes anything on it; the [history](#history) at the end says what changed. If you find a
connection that isn't here, that's a bug in this page or in the app: please [tell us](SECURITY.md).

[How to check all of this yourself](VERIFY.md).

## The short version

| # | Where | Why | When | Platforms | Turn it off |
|---|---|---|---|---|---|
| 1 | Your DNS service: Cloudflare `1.1.1.1` (default), Quad9 `9.9.9.9` or Google `8.8.8.8`, or your network's own | Answers the lookups Privatize doesn't block, so the internet keeps working | Every lookup that isn't blocked, while Privatize is on | All | Turn Privatize off, or pick another service |
| 2 | `privatizeapp.com/blocklist/` | Newer weekly lists | About once a week | All | Settings: "Update block lists automatically" |
| 3 | `threats.privatize.app` | Pro: new scam sites and the Premium list | About once an hour, with Pro | iPhone, Android | Turn off the Premium list or Malware and scams |
| 4 | `privatizeapp.com/api/feedback` | Feedback you send | Only when you tap Send | iPhone, Mac | Don't send feedback |
| 5 | `itunes.apple.com` and `*.mzstatic.com` (Apple) | App names and icons on the Apps page | Only if you switch it on | iPhone | Apps page: "Show app names and icons" |
| 6 | Any list address you add | Extra blocklists you chose | When added, then weekly | iPhone, Mac | Remove the list |
| 7 | `captive.apple.com` (Apple); on Android `connectivitycheck.gstatic.com` (Google) | Go fully offline's "Test it" | Only when you tap it | iPhone, Android | Don't tap it |
| 8 | Apple's services: App Store, iCloud, push, maps, age range | Buying Pro, syncing your list (optional), the Dynamic Island card, the photo map, age laws | See below | iPhone, Mac | See below |
| 9 | `api.privatize.net` | Linked Computers: using Pro on your computer | With Pro: when you use Linked Computers, then about once a day once a computer is linked | iPhone | Don't link a computer |
| 10 | Google Play, through the Google Play app on your phone | Buying Pro, and age laws | See below | Android | See below |

Nothing else. There is no analytics, no crash reporting service, no advertising, no account and no sign-in. The
iPhone and Mac apps contain no third-party code. The Android app is built with Google's Flutter toolkit. From 1.1.6 it also
includes two of Google Play's libraries, for buying Pro and for age laws. They talk to the Google Play app on your
phone (call 10).

**What every request carries.** On iPhone and Mac, every request Privatize makes uses one setup: a fixed
`User-Agent: Privatize`, `Accept-Language: en`, no cookies, no cache. So it doesn't name your iPhone model, your iOS
version or your languages. On Android, encrypted lookups and the list check carry the same fixed label and no language.
Like any connection on the internet, each one shows your IP address to the server it reaches.

## How the VPN works

Privatize's VPN runs entirely on your device. It isn't connected to any server of ours.

- **What it receives.** Normally, only your device's DNS lookups (the "what's the address of graph.facebook.com?"
  questions apps ask before they connect). iOS, macOS and Android send those to a small address inside the device
  that Privatize answers. Everything else, the actual traffic of your apps, goes out as usual and never passes
  through Privatize.
- **Blocked lookups** are answered on the device with "no such domain", so the connection never happens. For a site
  or link you opened yourself, the answer is an address inside the device that refuses the connection at once, so
  Privatize can show you why.
- **Allowed lookups** go to your DNS service (call 1 below).
- **The side-door guard** (iPhone and Mac Settings, Android too). Some apps skip the phone's lookups and ask a public
  DNS service directly. With the guard on, the well-known addresses of those services are routed into the VPN too,
  so those lookups are seen and handled the same way. Nothing extra leaves the device.
- **Ghost mode** (iPhone, Mac and Android). Every connection is routed into the VPN and dropped there. Nothing is
  forwarded, and Privatize makes none of its own requests either: no list checks, no Pro updates. iOS still lets a few
  of its own services go round any VPN.
- **Privatize's own requests** (the encrypted lookups, list checks) leave from the VPN itself, outside the tunnel,
  so they can't loop back into it.

## 1. Your DNS service

**Where.** The service you chose. Each is reached by its IP address, so the VPN never has to look up a name for itself.

| Choice | Encrypted (DNS over HTTPS) | Plain DNS (port 53) | Its privacy policy |
|---|---|---|---|
| Cloudflare (default) | `https://1.1.1.1/dns-query`, `https://1.0.0.1/dns-query` | `1.1.1.1`, `1.0.0.1`, `2606:4700:4700::1111`, `2606:4700:4700::1001` | [developers.cloudflare.com](https://developers.cloudflare.com/1.1.1.1/privacy/public-dns-resolver/) |
| Quad9 | `https://9.9.9.9/dns-query`, `https://149.112.112.112/dns-query` | `9.9.9.9`, `149.112.112.112`, `2620:fe::fe`, `2620:fe::9` | [quad9.net](https://quad9.net/privacy/policy/) |
| Google | `https://8.8.8.8/dns-query`, `https://8.8.4.4/dns-query` | `8.8.8.8`, `8.8.4.4`, `2001:4860:4860::8888`, `2001:4860:4860::8844` | [developers.google.com](https://developers.google.com/speed/public-dns/privacy) |
| Your network's own (iPhone, Mac) | No | The DNS server your Wi-Fi or mobile network hands out | Whoever runs that network |

**When.** For each lookup Privatize doesn't block, while Privatize is on.

**What is sent.** The DNS question exactly as your device asked it (the name and the kind of record), as an HTTPS
POST with `Content-Type: application/dns-message` and the fixed `User-Agent: Privatize`. The service sees your IP
address, as any DNS service does, including the one your network uses when Privatize is off.

**One lookup of our own.** When you let a blocked site through, Privatize looks up that site's address, a few times if
needed, until it's answered, so it can tell you the site opens now (iPhone). It's the same lookup your browser makes.
Since 1.1.7, Pro can let a site through for an hour or until you turn it off. While a site is let through, Privatize
looks it up again when the app starts fresh.

**What is not sent.** Anything else: not which app asked, not the blocked lookups, not your history, not a device
identifier.

**How it falls back.** Encrypted first. A lookup that fails is tried once more on the service's second address. If
encrypted lookups keep failing for a few seconds on a network (some hotel, school and office networks block them),
Privatize sends plain DNS to the same service for five minutes, so the internet keeps working, then tries encrypted
again. A plain answer that is too big for one packet is asked again over TCP. The app shows whether lookups are
encrypted, and stops saying so for ten minutes after any plain lookup. "Your network's own" is never encrypted.

**Why.** Something has to answer the lookups that aren't blocked, or nothing would load.

**Turn it off.** Turn Privatize off (lookups then go wherever they went before). Change the service in Settings ›
Advanced › DNS service on iPhone, on the Blocker page on Mac, or in Settings › Advanced on
Android.

## 2. Weekly list check: `privatizeapp.com/blocklist/`

**When.** iPhone and Mac: when you open the app, if a week has passed since the last check, or when you tap "Check
for new lists now". Android: when you open the app or in the background while protection is on, if a week has passed,
or when you tap "Check for new lists now".

**What is fetched.** First a small signed file, then the lists only if they are newer than the ones you have:

| File | Size | Platforms |
|---|---|---|
| `version.json` | under 1 KB | All |
| `version.sig` (Ed25519 signature) | under 1 KB | iPhone, Mac |
| `version.p256.sig` (ECDSA P-256 signature) | under 1 KB | Android |
| `blocklist.txt`, `blocklist-wild.txt`, `blocklist-security.txt` | a few MB each | All (Android's Google Play edition fetches only `blocklist-security.txt`) |
| `blocklist-adult.txt`, `blocklist-gambling.txt` | a few MB each | iPhone, Mac |

These are public files. You can download them yourself and compare.

**What is sent.** A plain HTTPS GET for each file, with the fixed label described above. Nothing about you or your
lookups. Our host, Cloudflare, sees your IP address. We count how many checks arrive each day from the totals
Cloudflare reports, as a rough idea of how many devices use Privatize. That count doesn't use IP addresses or
anything else that could tell one device from another.

<a id="signed-lists"></a>**How the lists are checked.** The app refuses an update unless every check passes:

1. `version.json` carries a valid signature from the key built into the app. A tampered website or a broken deploy
   can't change what devices block.
2. Its version is a real date, not more than two days ahead.
3. Each list matches the SHA-256 in the signed file.
4. Each list still looks like a list: a sane size, mostly plain domain names, not suddenly less than half the size
   of the one that shipped with the app, and it doesn't block a service the device needs (Apple's update and time
   servers, for example).
5. The old lists stay until the new ones are fully in place.

The public keys (you may check signatures with them; see [VERIFY.md](VERIFY.md#check-a-list-signature)):

```
Ed25519 (iPhone and Mac), raw 32-byte key, base64:
e7wOmUKPjbG6JGYYogzMGDoS3baQqTE1YEbsUWl5RBc=

ECDSA P-256 (Android), SubjectPublicKeyInfo DER, base64:
MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAEY3SS1FuWXC0b6RqI1KQL6OsuyofOEmGVCNPPW6zvjNgb552FlwM/0eTTCdPVv/LS4n+5hKJ+ll0ElRSe2Dj26A==
```

The signed file can also name the lowest app build it still supports, so a build with a known problem can ask to be
updated. An older signed file can't lower that again.

**Why.** New data collectors and scam sites appear every week. App updates are slower.

**Turn it off.** iPhone: Settings › Advanced › "Update block lists automatically". Mac: the same switch, in Settings.
Android: Settings › Advanced › "Update block lists automatically". With it off, the app uses the lists it shipped with until
you tap "Check for new lists now".

## 3. Pro: `threats.privatize.app`

**When, on iPhone.** Only with Privatize Pro, only while the Premium list is on, only while at least one of
"Ads and data collectors" or "Malware and scams" is blocking, and never in Ghost mode. The VPN asks about once an
hour. If the server doesn't answer, it waits an hour before asking again.

**When, on Android** (1.1.6 or later). Only with Privatize Pro, only while both "Malware and scams" and "Premium scam
list" are on: about once an hour while Privatize is on, when you open the app if an hour has passed, and once right
away when Pro starts or you turn one of those switches on. If the server doesn't answer, it waits an hour too.

**What is fetched.**

| File | What | When |
|---|---|---|
| `threats.json` + `threats.sig` | Signed description of the newest scam sites (version, count, SHA-256) | Hourly, only with Malware and scams on |
| `threats.txt` | Scam and malware sites reported since the weekly lists, up to 60,000 names | Only when newer |
| `premium.json` + `premium.sig` | Signed description of the Premium list | Hourly |
| `premium-collectors.txt`, `premium-threats.txt` | The Premium list's two parts, a few MB each | Only the part that changed, usually once a day |

Android takes `threats.p256.sig` and `premium.p256.sig` instead of the `.sig` files, asks for both descriptions each time,
and never fetches `premium-collectors.txt`: that half holds advertising companies, which an app from Google Play has to
leave alone.

**What is sent.** Plain HTTPS GETs with the fixed label. Nothing about you or your lookups, and nothing that says you
have Pro: the files are the same for everyone. Cloudflare sees your IP address. We may count daily totals, as for
the weekly check.

**How it's checked.** Signed with the same keys as the weekly lists (Ed25519 for iPhone, ECDSA P-256 for Android), and
marked `"kind": "threats"` or `"kind": "premium"`, so one signed file can't stand in for another. Each file must match its signed SHA-256 and line
count, stay under a fixed size, and be no older than 8 days (scam updates) or 14 days (Premium list), or it isn't
used. On Android both limits are 14 days.

**Sources.** The Premium list and scam updates are built from HaGeZi's DNS blocklists (Multi PRO and Threat
Intelligence Feeds, GPL-3.0) and the Phishing Database (MIT). Their licences are at
`threats.privatize.app/LICENSE.txt` and `threats.privatize.app/NOTICE.txt`.

**Why.** Scam sites live for hours or days. Weekly is too slow for them.

**Turn it off.** iPhone: turn off the Premium list switch on the block lists page, or Malware and scams for the scam
updates. Android: turn off Premium scam list or Malware and scams in Settings; either one stops all of it. It also stops
when Pro ends.

## 4. Feedback: `privatizeapp.com/api/feedback`

**When.** Only when you write a note in Send feedback (or report a Checkup step) and tap Send. iPhone and Mac.
Android has no feedback form in the app: its link opens our support page in your browser.

**What is sent.** An HTTPS POST of JSON:

- `kind`: problem, idea or other, and `message`: what you wrote.
- For a Checkup step report: which step, what's wrong with it, and the Settings path we showed.
- `email`: only if you typed one so we can reply.
- `details`: only if you switch on "Include app and device details": app version and build, device model, iOS or
  macOS version, whether Privatize was on and blocking, and your language and region setting. The screen shows
  exactly this before you send.
- A fixed header `X-OkayBlock-Client: okayblock-iOS/1`, the same for everyone.

Where the law asks for an age range and the answer is under 13 (or unknown), only the note is sent: no email, no
details.

**What is not sent.** Your activity log, your lists, your exceptions, your Checkup progress or score, photos,
contacts.

**Where it goes.** A small service of ours on Cloudflare files the note in The Okay Company's private issue tracker
on GitHub and keeps no copy. To stop floods, it counts notes per network address for ten minutes, under a scrambled
form of the address. We read notes with help from Anthropic's Claude. Kept up to 12 months after we've dealt with it.

**Why.** So you can tell us what's wrong.

**Turn it off.** It only happens when you tap Send. "Email it instead" sends the same note from your own mail app.

## 5. App names and icons (iPhone): Apple's App Store

**When.** Only on the Apps page, only if you switch on "Show app names and icons" (off by default), and only for
apps in an App Privacy Report you opened in Privatize.

**What is sent.** For each app not already known, `GET https://itunes.apple.com/lookup?bundleId=<the app's ID>`, and
then its small icon from Apple's image host (`*.mzstatic.com`). Apple's own apps are named from a built-in list and
never looked up.

**What is not sent.** The report itself, which domains each app contacted, or anything else.

**Who sees it.** Apple sees which app IDs are looked up, from your IP address. The switch says so.

**Turn it off.** Switch it off. Names then come from each app's ID, and the saved names and icons are deleted.

## 6. Extra blocklists you add (iPhone, Mac)

**When.** When you add a list by its web address, and about once a week after, when you open the app.

**What is sent.** An HTTPS GET to the address you typed, with the fixed label. Only `https://` addresses are
accepted, and a list over 20 MB is refused.

**Who sees it.** The site you chose sees your IP address. We don't run those sites and never learn which lists you use.

**Turn it off.** Remove the list.

## 7. "Test it" in Go fully offline (iPhone, Android)

**When.** Only when you tap Test it, while Ghost mode is on.

**What it does.** Tries to open one TCP connection on port 80, and closes it: on iPhone to `captive.apple.com`, on
Android to `connectivitycheck.gstatic.com`, the addresses those phones use to check they're online. It sends nothing
over it. If it gets through, Apple (or Google, on Android) sees your IP address.

**Why.** To show you whether anything can still get out.

## 8. Apple's services

These go to Apple, under Apple's terms and privacy policy. What we receive from Apple is said below.

- **App Store (StoreKit), iPhone.** When you open the Pro page, and when the app checks a plan you have, iOS fetches
  Pro's prices from the App Store. Buying, restoring purchases ("Restore") and renewals go through Apple. iOS tells
  Privatize on the device whether you have Pro. We get sales totals from Apple.
- **Apple's notices about Pro plans.** This isn't a connection your phone makes, but you should know about it. Since 21
  December 2026, when a Pro plan is bought, changes, renews, ends or is refunded, Apple's server tells ours
  (`api.privatize.net`). The notice holds the purchase's transaction IDs, the plan and its dates, whether it will renew,
  the price and currency, and which country's App Store it was. It doesn't hold your name, email, Apple Account or card.
  If you haven't linked a computer, our server doesn't keep the notice. If you have, it uses it to move your plan's end
  date (call 9).
- **Your age range, iPhone and Mac.** Only where a law requires apps to ask (Texas now, more states in 2027), Privatize
  asks the App Store for your age range when it opens. Apple answers with a range, never a birthday. The answer stays on
  the device, is never saved, and never reaches us. Where the law requires it, iPhone also shows Apple's notice about Pro.
- **The photo map, iPhone and Mac.** If you let Checkup count your photos, it can show where they were taken. The map is
  Apple Maps, which downloads map pictures for the area shown, so Apple can tell which area that is. The photos and their
  places aren't sent to us.
- **Ratings prompt, iPhone.** Privatize may ask iOS to show Apple's "rate this app" prompt. iOS decides whether to
  show it and handles any rating.
- **iCloud key-value storage, iPhone and Mac.** Only if you switch on "Sync your list with iCloud" (off by default).
  Your exceptions are kept in your own iCloud so your other devices get them. We can't read them.
- **The Dynamic Island card, iPhone.** The protection card on the Lock Screen and in the Dynamic Island can be
  redrawn by a broadcast through Apple's push service. Twice a minute, a small job of ours sends one identical
  "redraw" message to a broadcast channel. iOS joins the channel with Apple when the card starts; our job never
  hears from a phone, and the card draws today's numbers from the phone itself.
- **Notifications** (weekly summary, blocked-site popups, Pro alerts) are made on the device. They don't use a push
  service.

## 9. Linked Computers (iPhone): `api.privatize.net`

New in iPhone 1.1.5. Pro on iPhone includes the paid plan of our [command-line tool](https://privatize.net), so a
computer can use your plan without an account. This is the only call that sends us something about a purchase.

**When.** Only on iPhone, only with Privatize Pro:

- when you open the Linked Computers page, to show which computers are linked, even if none are yet
- when you scan or type a computer's code, and when you tap Connect, Not me or Unlink
- once a computer is linked from this phone, about once a day when the app checks your plan, so a renewal reaches it

**What is sent.** An HTTPS POST of JSON:

- `signed_transaction`: Apple's signed proof of your Pro plan, exactly as iOS gives it to the app. It holds the
  purchase's transaction IDs, the plan, its dates, the price and currency, which country's App Store it was, whether it
  came through Family Sharing, and a code Apple uses to tie the proof to the device, which we don't use.
- `code`: the code the computer shows, while you're linking it.
- `id`: which computer to unlink, when you tap Unlink.

"Not me" sends only the code. Since 1.1.6 these requests carry the fixed label too; 1.1.5 didn't, see the
[known gap](#known-gaps).

**What is not sent.** Your name, email, Apple Account, activity log, lists or anything your phone looked up. The camera
picture stays on the phone.

**What we keep.** Only if you link a computer: the plan's first transaction ID, its end date and, if it's refunded,
when. For each computer: a name such as "Mac" or "Windows PC" (or one you type), when it was linked and the last day it
was used. We don't keep the rest of the proof. The plan's ID and dates, and the computers' sign-ins, are deleted 30 days after the plan ends or is
refunded. Opening the page without linking keeps nothing. To stop floods we count requests under a scrambled form of the
network address for ten minutes. Cloudflare, our host, sees your IP address.

**Why.** So the computer gets Pro, and loses it when the plan ends.

**Turn it off.** Don't open Linked Computers. If you've linked one, tap Unlink. After that the phone may still send the
proof about once a day while you have Pro.

## 10. Google Play (Android): buying Pro, and age laws

New in Android 1.1.6. These go to Google, under Google's terms and
[privacy policy](https://policies.google.com/privacy). Privatize doesn't connect to Google for them itself: it asks the
Google Play app on your phone, and that app does the rest.

- **Buying Pro.** Google Play is asked for the plans and prices when you open the Pro page. It shows its own buying
  screen and takes the payment. Privatize also asks it which plan you have: when you open the app, when you tap Restore
  Purchases, before it sells you a plan, and, if you've bought one, about twice a day while Privatize is on. The answer
  stays on your phone. After you buy, it confirms the purchase to Google. The app sends us nothing about it.
- **What Google gives us about an order.** This isn't a connection your phone makes, but you should know about it. As the
  seller, we can see a record of each order in Google's console: an order number, the plan, the date, the price and tax,
  any refund, and the buyer's country, state, city and postcode. It doesn't hold your name, email address or card number.
- **Google's payment library** can report to Google about its own use. We removed the part that sends those reports, so
  they have nowhere to go.
- **Your age range.** Each time you open the app, it asks Google Play whether a law where you live makes apps ask for your
  age (Texas now, California and Brazil from January 2027). Only then does it ask for your age range, never your birthday.
  The answer is never saved, never reaches us, and is gone when the app closes. It decides one thing: whether Pro is
  offered.

**Turn it off.** You can't turn off the age law question, or the check for a plan. Neither tells us anything.

## Links you open

Buttons such as Privacy Policy, Terms, Support, the Checkup guides and opt-out pages open in your browser. Those are
your browser's requests, not the app's, and only happen when you tap.

## Privatize for Mac: app names

With app names switched on, a DNS proxy on your Mac notes which app made each lookup. It passes each lookup on,
unchanged, to the server it was meant for (normally Privatize's own VPN on the Mac), so it adds no new destination.
The notes stay on the Mac.

## Known gaps

We'd rather tell you than have you find it.

- **iPhone 1.1.5 names the iOS version to our server.** In 1.1.5, the requests in call 9 carry Apple's standard label:
  the app's name and build number, and the version of iOS's networking code, which points to your iOS version. They
  also carry your iPhone's preferred languages. Our server doesn't read or keep either. Later versions send only
  `Privatize` and `en`.
- **Older Android versions name the phone.** In Android 1.1.2 and earlier, the weekly list check carries Android's
  standard label, which names the Android version and the phone model (for example
  `Dalvik/2.1.0 (Linux; U; Android 15; Pixel 8 Build/…)`). Later versions send only `Privatize`.

## What this page doesn't cover

- Windows editions (not released yet).
- What iOS, macOS or Android do on their own (software updates, Apple's or Google's own checks). Some of Apple's
  services go round any VPN by design.
- The rest of the developer API at `api.privatize.net`, which the apps use only for Linked Computers. See
  [DEVELOPER-PLATFORM.md](DEVELOPER-PLATFORM.md).

## History

- **2026-12-31**: for iPhone 1.1.7 (365). No new connections. Added that a site you let through is looked up again when the
  app starts fresh, because Pro can now let one through until you turn it off (call 1).
- **2026-12-31**: for Android 1.1.6 (120), the first Android version with Privatize Pro. Added its hourly check (call 3),
  and buying Pro and the age range through Google Play (call 10).
- **2026-12-30**: for iPhone 1.1.6 (351). Linked Computers (call 9) now carries the fixed label like every other request,
  so that gap applies only to 1.1.5.
- **2026-12-29**: for iPhone 1.1.5 (347) and Android 1.1.5 (70). Added Linked Computers (call 9), Android's "Test it",
  and three things the first version left out: Apple's notices about Pro plans, the age range, and the photo map's
  pictures. Added that Linked Computers doesn't use the fixed label. Android's list check now sends only `Privatize`, and
  the privacy policy now covers Android, so those two gaps came out.
- **2026-12-20**: first version, for iPhone and Mac 1.1.4 (338) and Android 1.1.1.
