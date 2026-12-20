import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { gunzipSync } from "node:zlib";
import { fromSnapshot, normalizeHost, registrable, linkCandidates } from "../lib/lookup.mjs";

const snap = JSON.parse(gunzipSync(readFileSync(new URL("../dist/snapshot/privatize-snapshot.json.gz", import.meta.url))));
const { lookup, meta } = fromSnapshot(snap);

test("names the company behind an address", async () => {
  const r = await lookup("graph.facebook.com");
  assert.equal(r.company.id, "meta");
  assert.equal(r.data_collector, true);
  assert.equal(r.kind, "data_collector");
  const d = await lookup("https://ad.doubleclick.net/x?y=1");
  assert.equal(d.host, "ad.doubleclick.net");
  assert.equal(d.company.id, "google-ads");
});
test("services are named but not data collectors", async () => {
  const r = await lookup("api.stripe.com");
  assert.equal(r.company.id, "stripe");
  assert.equal(r.data_collector, false);
  assert.equal(r.kind, "service");
});
test("hosts people rely on are never reported", async () => {
  assert.equal((await lookup("captive.apple.com")).kind, "protected");
});
test("unknown hosts", async () => {
  const r = await lookup("example.org");
  assert.equal(r.kind, "unlisted");
  assert.equal(r.company, null);
});
test("normalizing", () => {
  assert.equal(normalizeHost("WWW.Example.COM."), "www.example.com");
  assert.equal(normalizeHost("example.com:443/path"), "example.com");
  assert.equal(normalizeHost("not a host"), null);
  assert.equal(normalizeHost("bücher.de"), "xn--bcher-kva.de");
  assert.equal(registrable("a.b.example.co.jp", meta.sharedEndings), "example.co.jp");
  assert.equal(registrable("me.github.io", meta.sharedEndings), "me.github.io");
  assert.deepEqual(linkCandidates("https://a.b.example.com/x"), ["a.b.example.com", "b.example.com", "example.com"]);
});
