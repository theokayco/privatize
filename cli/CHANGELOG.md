# Changelog

All notable changes to the Privatize CLI. Dates are UTC.

## 1.10.1

Easier for someone new.

- **The installer opens Privatize.** At the end, press Enter and the menu is there. Before, the window you installed from
  didn't know the word `privatize` yet. `PRIVATIZE_NO_OPEN=1` leaves the question out, and scripts and CI never get it.
- **It installs without curl.** A fresh Ubuntu has wget and no curl: `wget -qO- https://privatize.net/install.sh | sh`.
- **The menu comes first.** The first time no longer starts with a question about signing in. Sign in is in the menu.
- In a small window, the right side of the menu shows whole sentences, and more of the list below them.
- Long messages break between words, and no longer in the middle of one.
- On Windows, messages name the command that works there: `.\privatize.exe`, or its full path where Terminal has to be
  opened as administrator.

## 1.10.0

Your numbers keep going, and the menu does everything in one place.

- **It keeps counting.** `privatize live` no longer starts at zero each time. A small counter can keep running in the
  background, the way the Privatize app does, so the menu and live open with today's numbers and carry on from there.
  It's asked for once, with your password, the first time you open live or press w in the menu. `privatize count on`,
  `off` and `status` do the same from the command line. It counts and changes nothing. It keeps totals and the names of
  data collectors, never the sites you visit, and sends nothing. With blocking on in privatize itself, the filter counts,
  and nothing extra runs; if blocking was already on, `privatize block update` brings it up to date.
- **The right side of the menu changes with each item**, and shows this computer's own numbers: blocked today and in all,
  the top blocked companies, the day hour by hour, and what was just blocked.
- **Answers stay on the screen.** Who is this?, Check a link, Unblock a site, Sign in, Your plan and All commands work on
  the right side of the menu. Esc goes back. After live, privatize comes straight back to the menu.
- `privatize who facebook.com` now names the addresses under a site that collect data, when the site itself isn't listed.
- The swirl turns. It rests five minutes after the last key, and is still over ssh and with `PRIVATIZE_NO_MOTION=1`.
- The lists built in are from 21 December 2026.

## 1.9.0

A new menu.

- `privatize` on its own opens as a full screen, drawn like the panel on privatize.net: the swirl beside the name, whether
  blocking is on, the menu, and one big number with the figures behind it. It needs 64 columns by 21 rows; a smaller
  window shows the menu as before. Leaving it puts the terminal back as it was.
- In Apple's Terminal the name, the digits, the swirl and the icons are smooth artwork. For that, privatize adds one small
  font, `~/Library/Fonts/Privatize Art.ttf`, the first time the menu opens, and says so. To do without it, set
  `PRIVATIZE_NO_ART=1`; to remove it, delete the file. In other terminals, and over ssh, the menu is drawn in dots.
- With blocking on by privatize's own filter, it shows today's counts, what was blocked hour by hour and, while the menu
  is open, the addresses being blocked. The filter keeps the hourly numbers with its other counts, on this computer:
  numbers only, never addresses. If blocking was already on, `privatize block update` starts them. With the Privatize app
  blocking, the app's own counts stay in the app, and the menu shows what's on the list. Press w for live numbers there:
  it asks for your password, as `privatize live` does, and counts from then until you leave the menu.
- The light on it moves a little and rests after a minute. It's still with `PRIVATIZE_NO_MOTION=1`, and over ssh.
- Arrow keys, Enter, numbers and q work as before, and so do `NO_COLOR` and `--no-color`.

## 1.8.2

A new wordmark.

- The menu opens with PRIVATIZE in heavy slanted letters with a cut through the middle, the lettering on
  privatize.net, in the same green, and a light runs along it once (not with `PRIVATIZE_NO_MOTION=1`).
- In a window narrower than 76 columns the swirl makes room for the word; under 68 the menu says Privatize in plain text.

## 1.8.0

Simpler to use, and blocks more of the best-known data collectors.

- Fixed: `block` missed 15 data collectors that our own company map names, among them the Meta Pixel
  (`connect.facebook.net`), Meta's ad network, Snapchat's, Pinterest's and Bing's pixels, Firebase's logs and five
  location-data brokers. They're blocked now, with the filter and with a hosts file. The Privatize app blocked them
  already. If blocking is on, `privatize block update` (or `privatize update`) brings them in.
- Fixed: the short list for Windows and `--core` had `google-analytics.com` but not `www.google-analytics.com`, and
  the same for other companies, which a hosts file needs spelled out. It gained 788 everyday addresses, 3,127 in all.
- New: at a terminal, `block on`, `block off`, `block update`, `block page` and `allow` ask for your password
  themselves, so there's no `sudo` to type. In a script they say what to run, as before. Windows still needs Terminal
  opened as administrator.
- New: `privatize facebook.com` says whose address that is, and `privatize meta` shows the company. For one address
  at a terminal the answer is a few plain lines: whose it is, what they do, and whether it's blocked on this computer.
- New: `privatize update` gets the newest version. It checks the download against the release's checksum (and its
  signature, when cosign is installed) and tries it before replacing anything. `--check` only looks. privatize still
  never looks for updates by itself.
- New: `privatize completion zsh|bash|fish` finishes commands, options and company names with Tab.
- `privatize company` with no name lists every company. Names people use work too: `facebook`, `google`, `firebase`.
- `--help` lists commands by what they're for. Free commands are no longer listed under CLI Pro.

## 1.7.1

A new look for the menu.

- The menu is one card, like an app window: the Privatize swirl and wordmark, whether blocking is on, your plan
  and version, then the menu with a lit bar on the row you're on. The welcome screen uses the same card.
- The wordmark is drawn in thin lines that run from blue to cyan, wherever it appears. In a window narrower than
  58 columns, or without colour, the menu is the box as before.

## 1.7.0

Unblock a site you need, for an hour or for good, and an opt-in page that says why a site didn't open.

- New: `privatize allow <site>` unblocks a site for an hour (`--for 3h`, up to 30 days, or `--always`), and
  `--remove` blocks it again. `privatize allow` alone lists what's unblocked and what was blocked lately. It covers
  every address under the site, works with the filter and with a hosts file, and stays through `block off`.
  Scam sites need the command; the menu and the page never unblock them.
- New: the menu has "Unblock a site", with a numbered list of what was just blocked. In `live`, `u` unblocks the
  picked company's last blocked address (or the newest one) for an hour; unblocked sites are never blocked again
  there.
- New, opt-in: `sudo privatize block page on` shows a Privatize page instead of a broken one when you open a
  blocked site, with Go back, Unblock for 1 hour and Always allow. For https it makes a certificate that exists
  only on this computer, is used only for sites being blocked, and is deleted with `block page off` or `block off`.
  Pieces of other pages that are blocked get nothing back, as before. Nothing about the visit is sent anywhere.
- The wordmark's V reads as a V, and the Privatize swirl sits to its left.

## 1.6.2

A full review of the CLI, with every fix tested on a real Mac and Linux machine.

- New: `privatize` opens with an animated Privatize wordmark (still with `PRIVATIZE_NO_MOTION=1`). While the
  Privatize app blocks, the menu offers to open the app instead of a "Turn blocking off" that couldn't.
- The Privatize filter never leaves lookups pointed at a filter that isn't running, if it can't restart during an
  update. If settings can't be put back, it keeps what it saved, so running `block off` again finishes the job.
- The filter forwards to the DNS servers you chose yourself (like 1.1.1.1), not the network's, and off puts back
  your settings exactly, keeping any change you made while it was on. Switched-off network services are put back
  too. After moving to another network, it finds the new DNS servers as soon as lookups fail.
- The hourly `block update` never turns blocking off: behind a VPN it leaves the filter on, and if the filter has
  to stop, the compact list takes over. A newer list version now counts as an update.
- On Linux the filter's own answers keep EDNS, so systemd-resolved keeps using it with DNSSEC.
- Sign-in addresses (Apple ID, Microsoft and Google sign-in, Privatize itself) are never blocked, by a list,
  `block add` or live.
- `block on --no-filter`, `--core` or `--full` stops the filter, so the two never both block. `block off` says so
  when something couldn't be put back.
- A hosts-file section missing its last line no longer takes your own lines after it with it.
- live counts each tracking request once, fits any window width, offers "b block maybe" only when it can, blocks
  again the second time it opens from the menu, follows CSV logs, asks for the password once, and stops tcpdump on
  quit.
- Running with sudo no longer leaves settings in your home folder that only root can read. Ctrl-C ends a wait for
  the API. `company` answers from this computer when the API can't. `check` and `who` stop with an error rather
  than skip links after a very long line. A disconnected computer shows "sign in again". Your key is only ever
  sent over https.

## 1.6.1

- On a Mac with the Privatize app's VPN on, `privatize block` now knows the app is already blocking.
  `sudo privatize block on` says so and starts nothing; it removes the backup list or filter an earlier privatize
  left, since they aren't needed while the app blocks. `privatize block` says "Blocking is on: the Privatize app
  blocks data collectors on this Mac", and the menu shows "Blocking is on · by the Privatize app".
- `privatize live` counts what the app blocks as blocked, and doesn't try to add to the block itself while the app
  is the one blocking.
- `sudo privatize block off` removes only what privatize set up, and says the app keeps blocking until it's turned
  off in the app.

## 1.6.0

- New: on a Mac and on Linux, `privatize block` works the way the Privatize app does. `sudo privatize block on`
  starts the Privatize filter, a small service on the computer that the system sends its address lookups to. It
  answers data collectors (and, with CLI Pro, scam sites) itself with 0.0.0.0, so nothing goes out, and passes
  every other lookup on to the network's own DNS server, unchanged. Nothing is sent anywhere else.
- It blocks whole domains, so one entry covers every address under it (the hosts file could only block exact
  addresses), and its lists can be any size without slowing lookups down: the full lists and the hourly scam list
  are back on a Mac and Linux, in about 60 MB (macOS used up to 2.7 GB for the old big hosts file), and a lookup
  is checked in well under a millisecond.
- It catches data collectors hiding under a site's own address (metrics.example.com pointing at Adobe's servers)
  as it answers, and tells Firefox not to switch on its own encrypted DNS, which would go around it.
- Safe by design: if the filter stops, the system starts it again within seconds. If it keeps stopping, it puts
  the computer's lookups back by itself and the compact list in the hosts file takes over. `block off` puts
  everything back exactly as it was. Before switching, block checks that the network's DNS server answers, and
  after, that lookups really reach the filter; if not, nothing is changed and it uses the hosts file instead.
- `privatize live` reads every lookup from the filter: with no password for people who can use sudo, exact counts
  of what's blocked, and it blocks what gets through by telling the filter.
- `privatize block` shows today's lookups and how many were blocked. The hourly `block update` reads a new scam
  list without restarting the filter.
- `--no-filter` uses the compact list in the hosts file, as 1.5.4 did. Windows still uses the hosts file. On Linux
  the filter needs systemd-resolved (Ubuntu, Fedora and most others); elsewhere block uses the hosts file.
- What the filter can't see: lookups an app encrypts itself (DNS over HTTPS, iCloud Private Relay in Safari) and
  lookups a VPN takes over. `block status` says when lookups go somewhere else.

## 1.5.4

- Fixed: with blocking on, a Mac slowed down and sites stalled or failed to open. We measured why on a Mac: macOS
  loads the whole hosts file into memory and every lookup on the computer waits while it does, again after each
  change. With the 242,000 addresses of 1.5.2 that froze lookups for 10 to 15 seconds each time and used over a
  gigabyte; with CLI Pro's scam list (488,000) about a minute and up to 2.7 GB. Block now writes the compact list
  on a Mac and on Linux: the 40,000 data-collector addresses that matter most (still including the addresses
  under the domains, like `us-cds.taboola.com`), one line each on a Mac, which loads in under a second and adds
  in a fifth of a second. Live blocks what still gets through. `--full` writes the full lists anyway.
- On a Mac and on Linux the scam list is no longer added to the hosts file (it's too big for one);
  `privatize check` still checks links against it. `--full` adds it.
- If blocking is on from 1.5.2 or 1.5.3, `sudo privatize block update` (or on) switches it to the compact list.

## 1.5.3

- Fixed: with blocking on, `privatize live` slowed the internet. Each address it blocked rewrote the hosts file and
  told the Mac to forget every address it had looked up, several times a minute, and pages stalled while the Mac
  read the large file again. Live now adds what gets through at most every 30 seconds, and leaves the Mac's
  address memory alone.
- Fixed: after live, the menu could miss key presses (Enter seemed to do nothing). Live now stops reading keys when
  it closes.
- Live no longer blocks a site's own main address (like `www.` or the bare name) because it leads to a data
  collector; it marks it in disguise, and `b` blocks it if you want.

## 1.5.2

- `privatize block` blocks far more of what gets through. A hosts file blocks exact addresses only, so blocking
  `taboola.com` left `us-cds.taboola.com` open. Block now also writes out about 75,000 addresses known to be used
  under the data-collector domains (from 1Hosts Lite, MPL-2.0): about 242,000 addresses on a Mac or Linux.
- With blocking on, `privatize live` shows what's blocked as well as what got through: the big number is what was
  blocked, each line in Just now ends with blocked or got through, and anything that gets through is blocked right
  away (it ends with blocked now).
- Live finds data collectors hiding under a site's own address, such as a site's `metrics.` address that leads to
  Adobe, from where the address points, and blocks them. Addresses that aren't on any list but whose name says
  tracking (`analytics.`, `telemetry.`, `pixel.`…) are marked maybe tracking, and `b` blocks them.
- New: `sudo privatize block add <address>` adds addresses to the block. They stay through `block update`, and
  `block off` removes them with the rest.

## 1.5.1

- The menu opens with a box at the top, like `claude`: whether blocking is on, for how many addresses, and your plan.
- `privatize live` knows when blocking is on. It says so at the top, counts what still got through, and no longer
  says "Watching only". Blocked addresses are stopped on the computer before anything is sent, so they don't show.
- Turning blocking on from the menu opens live straight after, to show what still gets through.

## 1.5.0

- Type `privatize` on its own for a menu: watch live, turn blocking on or off (it asks for your password itself),
  check a link, look up an address or a company, sign in. Piped or with a command, nothing changed.
- The first time, a welcome offers to link this computer with the Privatize app on your phone, sign in with email,
  or skip. Everything free works without signing in.
- The QR code for the app is bigger when the window has room, with the full margin scanners expect, and the code
  to type by hand is shown under it.
- `privatize login --browser` signs in with your email in the browser, with no QR code.
- On Windows the menu works with the arrow keys too, and an older console window turns colour codes on instead of
  showing stray characters.
- The bottom line of `privatize live` now says how to block what it shows.

## 1.4.0

- New: `privatize block` blocks data collectors on the whole computer, for every app and browser.
  `sudo privatize block on` adds their addresses (about 167,000) to the hosts file, IPv4 and IPv6, in one marked
  section; `sudo privatize block off` removes exactly that section. Free. With CLI Pro it also blocks the hourly
  scam list, and `block update` keeps it current.
  - Your own lines and names you've mapped yourself are never changed. Sign-in pages and other protected addresses
    are never blocked. The first run keeps a copy of your hosts file (`hosts.privatize-backup`).
  - Nothing runs in the background, and nothing about what you visit is sent anywhere.
  - On Windows (in Terminal opened as administrator) it blocks the core list: the 2,321 most common data-collector
    addresses. Windows reads the hosts file slowly, and lookups wait while it does: about 2 seconds for the core list,
    many minutes for the full lists. `--core` uses the core list on a Mac or Linux too.
- `sudo` commands find the CLI Pro licence of the person who ran sudo, also on Linux, where sudo gives root its own
  home folder.
- The Microsoft Store edition opens from the Start menu with a window that stays until you press Enter.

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
