# Security policy

Thank you for looking. If you found a problem in Privatize, in this repository or in our developer platform, please
tell us privately first, so we can fix it before others can use it.

## How to report

Email **security@privatize.app** with:

- what you found and where (app and version, URL, file),
- steps to see it again, and what someone could do with it,
- a capture or proof of concept if you have one,
- how you'd like to be credited, or that you'd rather not be.

Plain words are perfect. One good paragraph is enough to start.

Encrypting your report is optional. If you'd like to, ask for our PGP key in a first email with no details, or use
GitHub's private vulnerability reporting on the repository ("Security" tab, "Report a vulnerability"), which keeps
the report between you and us.

Please don't open a public issue for a security problem.

## What's in scope

- The Privatize apps for iPhone, Mac and Android: the VPN, list updates and signature checks, anything that sends
  more than [NETWORK.md](NETWORK.md) says, anything that lets another app or site read what Privatize keeps.
- Our servers: `privatize.app`, `privatizeapp.com` (list files and feedback), `threats.privatize.app`,
  `api.privatize.net` and `developer.privatize.net` (accounts, keys, billing, sign-in links).
- The open code in [github.com/theokayco/privatize](https://github.com/theokayco/privatize): the lists build, the
  CLI, the libraries, the MCP server, the scan action.
- Leaked keys: if you find a Privatize API key (`pvz_live_…`) in public, tell us and we'll revoke it. GitHub's
  secret scanning may already have done so.

**Not in scope:** problems in Apple's, Google's, Cloudflare's or Stripe's own services (please report those to them);
reports that only say a header is missing without showing harm; denial of service by sheer traffic; social
engineering or physical attacks on our people; the public demo key
`pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01`, which is meant to be public.

**A wrong company in the company map is not a security problem.** Please
[report it here](https://github.com/theokayco/privatize/issues/new?template=wrong-company.yml) instead.

## What we promise

- **Reply within 3 working days** to say we have your report.
- **A first assessment within 10 working days**: whether we can confirm it, and how serious we think it is.
- **Updates at least every 2 weeks** until it's fixed.
- **A fix as fast as the problem deserves.** For serious problems we aim for days, not weeks. App fixes also wait on
  app store review, which we don't control.
- **Credit**, if you'd like it, in the release notes and in this repository.
- **We'll agree a publication date with you.** Our default is 90 days after your report, or sooner once a fix is out.

We're a small company and don't run a paid bug bounty today.

## Safe harbour

If you act in good faith under this policy, we will not take legal action against you or report you to the police
for your research, and we'll treat it as authorised. Good faith means you:

- only test against your own accounts, devices and data, or the test keys and test mode our docs describe,
- don't read, keep, change or delete other people's data; if you come across some, stop, tell us, and delete your copy,
- don't degrade our services for others (no heavy automated scanning, no denial of service),
- give us reasonable time to fix the problem before you share it,
- don't ask for payment in exchange for not disclosing.

If in doubt, ask us first. If someone else takes legal action against you for research that followed this policy,
we'll make it clear that we authorised it.
