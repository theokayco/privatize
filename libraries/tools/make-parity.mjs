// Writes the expected answers every offline port must give, using the reference algorithm (lists/lib/lookup.mjs).
//   node tools/make-parity.mjs
// fixtures/parity-mini.json: tricky inputs against fixtures/mini-snapshot.json (always tested).
// fixtures/parity-real.json.gz: a sample of real names against lists/dist/snapshot (tested when the snapshot is there).
import { readFileSync, writeFileSync } from "node:fs";
import { gunzipSync, gzipSync } from "node:zlib";
import { fromSnapshot, linkCandidates } from "../../lists/lib/lookup.mjs";

const here = (p) => new URL(p, import.meta.url);
export const TRICKY = [
  "graph.facebook.com", "https://ad.doubleclick.net/x?y=1", "WWW.Example.COM.", "example.com:443/path", "not a host",
  "bücher.de", "BÜCHER.de", "münchen.de/path", "https://bücher.de/x", "xn--bcher-kva.de", "user@host.example.com",
  "[::1]", "http://[::1]/", "1.2.3.4", "999.1.1.1", "*.doubleclick.net", "api.stripe.com", "stripe.com", "captive.apple.com",
  "x.ads.example.co.uk", "a.b.scam.example.com", "scam.example.com", "me.github.io", "", "   ", "localhost", "a_b.example.com",
  "-bad.com", "exa mple.com", "ftp://Files.Example.org:21/x", "example.com?x=1", "example.com#f", "a..b.com",
  "pixel.example.net", "sub.pixel.example.net", "adult.example.org", "www.bet.example.org", "cdn.facebook.net",
  "x.y.z.example.co.jp", "bucket.s3.amazonaws.com", "foo.bar.s3.amazonaws.com", "example.com.", "EXAMPLE.com:8080",
  "https://user:pw@login.doubleclick.net:8443/p", "doubleclick.net/", "https://", "mailto:someone@example.com",
  "a".repeat(64) + ".com", "a".repeat(63) + ".com", ("abc." ).repeat(70) + "com",
];

const mini = JSON.parse(readFileSync(here("fixtures/mini-snapshot.json"), "utf8"));
const answer = async (lookup, input) => ({ input, result: await lookup(input), candidates: linkCandidates(input) });
{
  const { lookup } = fromSnapshot(mini);
  const cases = [];
  for (const input of TRICKY) cases.push(await answer(lookup, input));
  writeFileSync(here("fixtures/parity-mini.json"), JSON.stringify(cases, null, 1) + "\n");
  console.log("parity-mini.json:", cases.length, "cases");
}
{
  const snap = JSON.parse(gunzipSync(readFileSync(here("../../lists/dist/snapshot/privatize-snapshot.json.gz"))));
  const { lookup } = fromSnapshot(snap);
  const pick = (arr, n) => { const out = []; const step = Math.max(1, Math.floor(arr.length / n)); for (let i = 0; i < arr.length && out.length < n; i += step) out.push(arr[i]); return out; };
  const inputs = [...TRICKY];
  for (const [name, list] of Object.entries(snap.lists)) for (const h of pick(list, 300)) inputs.push(h, "www." + h, "deep.sub." + h);
  for (const c of snap.companies) for (const d of c.domains.slice(0, 2)) inputs.push(d, "x." + d);
  inputs.push(...snap.protected, "example.org", "privatize.app", "api.stripe.com");
  const cases = [];
  for (const input of inputs) { const { result } = await answer(lookup, input); cases.push({ input, result }); }
  writeFileSync(here("fixtures/parity-real.json.gz"), gzipSync(JSON.stringify({ list_version: snap.list_version, map_version: snap.map_version, cases })));
  console.log("parity-real.json.gz:", cases.length, "cases for", snap.list_version, snap.map_version);
}
