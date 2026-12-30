# Check it yourself

[NETWORK.md](NETWORK.md) says what the Privatize apps send. You don't have to take our word for it. This page shows
three ways to watch, from easiest to most thorough. None needs our help, an account or our code.

1. [Watch the app's web requests with a proxy](#1-watch-web-requests-with-a-proxy) (Proxyman, Charles or mitmproxy).
2. [Watch every packet](#2-watch-every-packet) the iPhone, Mac or Android phone sends (Wireshark).
3. [Check the list signatures](#check-a-list-signature) with OpenSSL.

A good first test: put the phone down for an hour with Privatize on and nothing else open. You should see DNS
lookups going to your DNS service, and, at most, one small check of `privatizeapp.com/blocklist/version.json` a week
and, with Pro, `threats.privatize.app` once an hour. Nothing else from Privatize.

## What normal looks like

| You'll see | It's call | Looks like |
|---|---|---|
| HTTPS to `1.1.1.1` or `1.0.0.1` port 443 (or Quad9's or Google's addresses) | 1, encrypted lookups | Many small POSTs to `/dns-query`, `Content-Type: application/dns-message`, `User-Agent: Privatize`. No server name (SNI) in the TLS handshake, because they're addressed by IP |
| UDP or TCP to the same addresses on port 53 | 1, plain lookups | Only while a network blocks encrypted lookups, for five minutes at a time, or with "your network's own" DNS chosen |
| `privatizeapp.com` `GET /blocklist/version.json` and `version.sig` | 2 | About once a week, when you open the app. The lists follow only when newer |
| `threats.privatize.app` `GET /threats.json`, `/premium.json` and their `.sig` | 3 | About once an hour, iPhone with Pro only |
| `privatizeapp.com` `POST /api/feedback` | 4 | Only when you tap Send |
| `itunes.apple.com/lookup?bundleId=…` | 5 | Only with "Show app names and icons" on |
| `api.privatize.net` `POST /v1/app/…` | 9 | Only with Pro: when you use Linked Computers, then about once a day once a computer is linked |
| A lookup answered "no such domain" by the phone itself | Blocking | Blocked lookups never leave the device: you won't see them on the network at all |

Everything Privatize sends from iPhone or Mac carries `User-Agent: Privatize` and `Accept-Language: en`, and no
cookies. In iPhone 1.1.5, Linked Computers was the one exception
(see NETWORK.md, [Known gaps](NETWORK.md#known-gaps)).

## 1. Watch web requests with a proxy

A proxy sits between the device and the internet and shows each web request. To read HTTPS, it needs you to trust
its own certificate on the device. Remove that trust when you're done.

### On a Mac, for the iPhone (Proxyman or Charles)

[Proxyman](https://proxyman.io) and [Charles](https://www.charlesproxy.com) are Mac apps with a guided iPhone setup.
The steps are much the same:

1. On the Mac, open the proxy app and note the Mac's IP address and the port it shows (often 9090 or 8888).
2. On the iPhone, on the same Wi-Fi: Settings › Wi-Fi › the ⓘ next to your network › Configure Proxy › Manual.
   Enter the Mac's address and the port.
3. In Safari on the iPhone, open the certificate page the proxy names (Proxyman: `http://proxy.man/ssl`; Charles:
   `chls.pro/ssl`) and install the profile in Settings › General › VPN & Device Management.
4. Settings › General › About › Certificate Trust Settings: switch on full trust for that certificate.
5. Add `privatizeapp.com`, `threats.privatize.app`, `api.privatize.net`, `itunes.apple.com` and `1.1.1.1` to the proxy's HTTPS reading list
   (Proxyman: "Enable only this domain"; Charles: Proxy › SSL Proxying Settings).
6. Open Privatize and use it as usual. To make a weekly check happen now: Settings › Advanced › "Check for new lists now".
7. Look at each request's headers and body. You should find only what NETWORK.md describes.

When you're done: turn the Wi-Fi proxy off, and delete the profile.

### With mitmproxy (free, open source, any computer)

1. Install [mitmproxy](https://mitmproxy.org) (`brew install mitmproxy` on a Mac, or `pipx install mitmproxy`).
2. Run `mitmweb --listen-port 8080`. A page opens in your browser showing each request.
3. On the iPhone, set the Wi-Fi proxy to your computer's address and port 8080 (step 2 above).
4. In Safari on the iPhone, open `http://mitm.it`, install the iOS profile, and switch on full trust for it (steps 3
   and 4 above).
5. Use Privatize. Filter with `~d privatizeapp.com | ~d privatize.app | ~d privatize.net | ~d 1.1.1.1`.

To save everything to a file you can share: `mitmdump -w privatize.flows`.

### Things a proxy changes, so you aren't surprised

- **Encrypted lookups may fall back.** Privatize checks the certificate of its DNS service. If the proxy's
  certificate is refused, encrypted lookups fail, and after a few seconds Privatize sends plain DNS on port 53 for
  five minutes. That's the fallback working, and the app will stop saying lookups are encrypted. Trusting the proxy's
  certificate fully (step 4) usually avoids it.
- **The side-door guard.** With the guard on, connections from apps to public DNS services' addresses are refused.
  That includes a proxy app on the same phone that tries to use them.
- **Apple's own requests.** You'll also see iOS's own traffic. Some Apple services refuse proxies or go round any VPN.

### On the Mac itself

1. Open Proxyman or Charles. Each offers to set itself as the Mac's system proxy (Proxyman: "Automatically override
   macOS proxy"; Charles: Proxy › macOS Proxy) and to install and trust its certificate in Keychain Access.
2. Open Privatize for Mac and use it. Requests from Privatize's VPN may not follow the system proxy; use section 2
   below to see those.
3. To see which program opens which connection, [LuLu](https://objective-see.org/products/lulu.html) (free, open
   source) or Little Snitch show each connection by app as it happens. Privatize's VPN shows as its own system
   extension.

### On Android

Apps on Android 7 and later don't trust certificates you install yourself, and Privatize doesn't opt in, so a proxy
can't read its HTTPS. Use section 2 instead: you'll see where each connection goes, when, and how big it is. The
files themselves are public, so you can fetch them and compare sizes.

## 2. Watch every packet

This shows everything, including the plain DNS and the encrypted lookups a proxy may miss. You won't be able to read
inside HTTPS, but you'll see every destination, port, time and size.

### iPhone over a cable, with a Mac (rvictl)

Apple's own tool makes a copy of the iPhone's network traffic appear on the Mac.

1. Connect the iPhone to the Mac with a cable and tap Trust. Install Xcode or its command-line tools.
2. Find the iPhone's ID: `xcrun xctrace list devices`, or in Finder, click the serial number under the iPhone's name
   until it shows the UDID.
3. Run `rvictl -s <UDID>`. A new interface, `rvi0`, appears.
4. Watch it: `sudo tcpdump -i rvi0 -n` or open [Wireshark](https://www.wireshark.org) and pick `rvi0`.
5. When done: `rvictl -x <UDID>`.

Useful filters in Wireshark:

```
host 1.1.1.1 or host 1.0.0.1               encrypted and plain lookups to Cloudflare
udp.port == 53 or tcp.port == 53           plain DNS only (should be rare)
tls.handshake.extensions_server_name contains "privatize"     list checks and Pro updates
dns.qry.name contains "privatize"          the device looking up our hosts
```

### Mac

Open Wireshark and pick your Wi-Fi (usually `en0`), or run `sudo tcpdump -i en0 -n host 1.1.1.1 or port 53`.
Privatize's own requests leave from the VPN's extension on this interface.

### Any device, at the network

To watch a phone without touching it, capture where its traffic passes: a Mac sharing its internet over Wi-Fi
(System Settings › General › Sharing › Internet Sharing, then capture on the bridge interface in Wireshark), a router
that can capture packets, or a Pi-hole or other DNS server you run, if you choose "your network's own" DNS in Privatize.

## What the VPN's own DNS traffic looks like

Inside the device, apps ask a small address that belongs to Privatize's VPN (on iPhone and Mac it's `10.111.222.2`).
Privatize answers blocked names itself, and sends each allowed lookup on:

- **Encrypted (the usual case):** an HTTPS POST to `https://1.1.1.1/dns-query` (or the other service you picked). On
  the network that's a TLS connection to `1.1.1.1:443`, kept open and reused. There's no server name in the
  handshake, so your network sees only that you're using Cloudflare's DNS, not which names.
- **Plain (fallback):** a normal DNS packet on UDP port 53 to `1.1.1.1`, then `1.0.0.1`, then an IPv6 address if
  needed. If the answer is too big for one packet, the same question over TCP port 53.
- **Blocked:** nothing at all on the network. The lookup is answered "no such domain" inside the device.
- **A blocked site you opened:** answered with `10.111.222.2`, which refuses the connection at once so Privatize can
  show you why. You'll see no connection leave the device.

To prove a name was blocked on the device and not by the network: look it up with Privatize on and off. For example,
with a Mac on the same network, `dig @1.1.1.1 graph.facebook.com` gets a real answer, while the iPhone with Privatize
on gets "no such domain" and nothing appears in the capture.

## Check a list signature

Anyone can check that the lists devices download were signed by us. You need OpenSSL 3 or later (on a Mac,
`brew install openssl`; the built-in LibreSSL can't do Ed25519).

```sh
mkdir privatize-check && cd privatize-check
for f in version.json version.sig version.p256.sig; do curl -sO "https://privatizeapp.com/blocklist/$f"; done

# Ed25519, the key in the iPhone and Mac apps (the same raw key as in NETWORK.md, wrapped as a PEM file)
cat > ed25519.pem <<'KEY'
-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAe7wOmUKPjbG6JGYYogzMGDoS3baQqTE1YEbsUWl5RBc=
-----END PUBLIC KEY-----
KEY
base64 -d -i version.sig -o version.sig.bin        # Linux: base64 -d version.sig > version.sig.bin
openssl pkeyutl -verify -pubin -inkey ed25519.pem -rawin -in version.json -sigfile version.sig.bin
# → Signature Verified Successfully

# ECDSA P-256, the key in the Android app
cat > p256.pem <<'KEY'
-----BEGIN PUBLIC KEY-----
MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAEY3SS1FuWXC0b6RqI1KQL6OsuyofOEmGVCNPPW6zvjNgb552FlwM/0eTTCdPVv/LS4n+5hKJ+ll0ElRSe2Dj26A==
-----END PUBLIC KEY-----
KEY
base64 -d -i version.p256.sig -o version.p256.der
openssl dgst -sha256 -verify p256.pem -signature version.p256.der version.json
# → Verified OK

# Then check a list against the signed hashes
curl -sO https://privatizeapp.com/blocklist/blocklist.txt
shasum -a 256 blocklist.txt          # compare with "blocklist.txt" in version.json
```

The Pro files work the same way with the Ed25519 key: `threats.json` with `threats.sig`, and `premium.json` with
`premium.sig`, at `https://threats.privatize.app/`.

We ran these exact commands on 20 December 2026 against the live files, and every signature checked out.

## Found something?

If you see a connection NETWORK.md doesn't explain, or something sent that it says isn't, please tell us: see
[SECURITY.md](SECURITY.md). Include what you saw, when, the app version, and a capture if you can. We'll answer, fix
the app or the page, and credit you if you'd like.
