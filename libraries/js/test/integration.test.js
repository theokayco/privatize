// Integration test against a running API (the local dev server by default). Uses the public demo key: 10 requests a
// minute, so this file makes 6 counted calls. Run: PRIVATIZE_INTEGRATION=1 node --test test/integration.test.js
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import Privatize, { AuthenticationError, PermissionDeniedError } from "../src/index.js";
import { loadSnapshot } from "../src/offline.js";

const run = process.env.PRIVATIZE_INTEGRATION === "1";
const baseUrl = process.env.PRIVATIZE_API_BASE || "http://localhost:8917";
const DEMO = "pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01";
const client = new Privatize({ apiKey: process.env.PRIVATIZE_API_KEY || DEMO, baseUrl });
const opts = { skip: !run && "set PRIVATIZE_INTEGRATION=1", timeout: 180_000 };
const LISTED_LINK = "https://1-apple.com.tw/login"; // on the scam feed in the local data

test("lookupDomain names Meta, and the offline snapshot agrees", opts, async () => {
  const d = await client.lookupDomain("graph.facebook.com");
  assert.equal(d.company.name, "Meta");
  assert.equal(d.company.role_label, "Social network");
  assert.ok(d.list_version && d.updated_at && Array.isArray(d.sources));
  assert.match(d.requestId, /^req_/);
  assert.equal(typeof d.rateLimit.limit, "number");
  const snap = new URL("../../../lists/dist/snapshot/privatize-snapshot.json.gz", import.meta.url);
  if (existsSync(snap)) {
    const off = await loadSnapshot(snap.pathname);
    if (off.list_version === d.list_version) {
      const o = await off.lookupDomain("graph.facebook.com");
      for (const k of ["host", "data_collector", "kind", "lists", "match", "company"]) assert.deepEqual(o[k], d[k], k);
    }
  }
});

test("getCompany and listCompanies", opts, async () => {
  const meta = await client.getCompany("meta");
  assert.equal(meta.object, "company");
  assert.ok(meta.domains.includes("graph.facebook.com"));
  const page = await client.listCompanies({ limit: 2 });
  assert.equal(page.data.length, 2);
  assert.equal(typeof page.has_more, "boolean");
});

test("checkLinkPrivately gives the same answer as checkLink", opts, async () => {
  const plain = await client.checkLink(LISTED_LINK);
  const priv = await client.checkLinkPrivately(LISTED_LINK);
  assert.equal(plain.verdict, "listed");
  assert.deepEqual({ host: priv.host, verdict: priv.verdict, match: priv.match }, { host: plain.host, verdict: plain.verdict, match: plain.match });
  assert.equal(priv.list_version, plain.list_version);
});

test("errors come back as PrivatizeError", opts, async () => {
  const bad = new Privatize({ apiKey: "pvz_live_sk_not_a_real_key", baseUrl, maxRetries: 0 });
  const e = await bad.lookupDomain("example.org").catch((e) => e);
  assert.ok(e instanceof AuthenticationError && e.isInvalidKey);
  assert.match(e.requestId, /^req_/);
  assert.match(e.docUrl, /errors#invalid_key$/);
  const demoBatch = await client.lookupDomains(["example.org"]).catch((e) => e);
  assert.ok(demoBatch instanceof PermissionDeniedError || !(demoBatch instanceof Error), "the demo key can't batch");
});
