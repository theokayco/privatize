import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { gunzipSync } from "node:zlib";
import { missingCollectors, leftOutProblems } from "../lib/known.mjs";
import { fromSnapshot } from "../lib/lookup.mjs";

const read = (p) => readFileSync(new URL(p, import.meta.url));
const { companies } = JSON.parse(read("../src/companies.json"));
const { named_not_blocked: leftOut, protected: rely } = JSON.parse(read("../src/meta.json"));
const snap = JSON.parse(gunzipSync(read("../dist/snapshot/privatize-snapshot.json.gz")));
const built = { collectorDomain: snap.lists["data-collectors"], collectorExact: snap.lists["data-collectors-exact"] };

test("adds only a data collector's domains that no list covers", () => {
  const lists = { collectorDomain: ["ads.example"], collectorExact: ["log.b.example"] };
  const map = [{ data_collector: true, domains: ["x.ads.example", "log.b.example", "new.example", "shop.example"] },
               { data_collector: false, domains: ["pay.example"] }];
  assert.deepEqual(missingCollectors(lists, map, { "shop.example": "its own shop" }), ["new.example"]);
  assert.deepEqual(missingCollectors(lists, map), ["new.example", "shop.example"]);
});
test("a name left out needs a reason and a place in the map", () => {
  const map = [{ data_collector: true, domains: ["a.example"] }];
  assert.deepEqual(leftOutProblems(map, { "a.example": "why" }), []);
  assert.equal(leftOutProblems(map, { "a.example": " " }).length, 1);
  assert.equal(leftOutProblems(map, { "b.example": "why" }).length, 1);
  assert.deepEqual(leftOutProblems(companies, leftOut), []);
});
test("every data collector in the map is on a built list or left out for a reason", () => {
  assert.deepEqual(missingCollectors(built, companies, leftOut), []);
});
test("the best-known ones are blocked, with what's under them", async () => {
  const { lookup } = fromSnapshot(snap);
  for (const h of ["connect.facebook.net", "graph.facebook.com", "tr.snapchat.com", "ct.pinterest.com", "bat.bing.com",
                   "www.google-analytics.com", "www.googletagmanager.com"])
    assert.deepEqual((await lookup(h)).lists, ["data_collectors"], h);
});
test("sites people use, and hosts devices rely on, aren't on the data collector lists", () => {
  const on = new Set([...built.collectorDomain, ...built.collectorExact]);
  const covered = (h) => h.split(".").some((_, i, a) => i < a.length - 1 && on.has(a.slice(i).join(".")));
  for (const h of ["facebook.com", "www.facebook.com", "instagram.com", "www.instagram.com", "snapchat.com", "pinterest.com",
                   "www.bing.com", "tiktok.com", "googleapis.com", "firestore.googleapis.com", "fcm.googleapis.com",
                   "hubspot.com", "klaviyo.com", "optimizely.com", ...rely])
    assert.equal(covered(h), false, h);
});
