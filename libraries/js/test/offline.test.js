// Offline lookups give the same answers as the reference algorithm (lists/lib/lookup.mjs). Run: node --test
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, existsSync, writeFileSync, mkdtempSync } from "node:fs";
import { gunzipSync, gzipSync } from "node:zlib";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createServer } from "node:http";
import { loadSnapshot, OfflineLookup } from "../src/offline.js";

const fixtures = new URL("../../tools/fixtures/", import.meta.url);
const mini = JSON.parse(readFileSync(new URL("mini-snapshot.json", fixtures), "utf8"));
const strip = (r) => { const { object, list_version, updated_at, sources, ...rest } = r; return rest; };

test("answers like the API: object, stamp, company", async () => {
  const off = new OfflineLookup(mini);
  const r = await off.lookupDomain("graph.facebook.com");
  assert.equal(r.object, "domain");
  assert.equal(r.company.name, "Meta");
  assert.equal(r.company.role_label, "Social network");
  assert.equal(r.list_version, "2026-12-14");
  assert.deepEqual(r.sources, mini.sources);
  await assert.rejects(off.lookupDomain("not a host"), (e) => e.code === "invalid_host");
  const b = await off.lookupDomains(["doubleclick.net", "DoubleClick.net", "bad host"]);
  assert.equal(b.count, 2);
  assert.deepEqual(b.data[1], { host: "bad host", error: "invalid_host" });
});

test("loads gzip files, plain JSON files and bytes", async () => {
  const dir = mkdtempSync(join(tmpdir(), "pvz-"));
  writeFileSync(join(dir, "s.json.gz"), gzipSync(JSON.stringify(mini)));
  writeFileSync(join(dir, "s.json"), JSON.stringify(mini));
  for (const src of [join(dir, "s.json.gz"), join(dir, "s.json"), new Uint8Array(gzipSync(JSON.stringify(mini)))]) {
    const off = await loadSnapshot(src);
    assert.equal((await off.lookupDomain("ad.doubleclick.net")).company.id, "google-ads");
  }
});

test("downloads from GET /v1/snapshot", async () => {
  const server = createServer((req, res) => { res.writeHead(req.url === "/v1/snapshot" ? 200 : 404, { "content-type": "application/gzip" }); res.end(gzipSync(JSON.stringify(mini))); });
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  try {
    const off = await loadSnapshot(null, { baseUrl: `http://127.0.0.1:${server.address().port}` });
    assert.equal((await off.lookupDomain("api.stripe.com")).kind, "service");
  } finally { server.close(); }
});

test("parity with the reference on tricky inputs (mini snapshot)", async () => {
  const off = new OfflineLookup(mini);
  const cases = JSON.parse(readFileSync(new URL("parity-mini.json", fixtures), "utf8"));
  for (const c of cases) {
    const got = await off.lookupDomain(c.input).then(strip, (e) => ({ error: e.code }));
    assert.deepEqual(got, c.result, JSON.stringify(c.input));
  }
});

const real = new URL("../../../lists/dist/snapshot/privatize-snapshot.json.gz", import.meta.url);
test("parity with the reference on real names (real snapshot)", { skip: !existsSync(real) && "lists/dist snapshot not here" }, async () => {
  const off = await loadSnapshot(real.pathname);
  const exp = JSON.parse(gunzipSync(readFileSync(new URL("parity-real.json.gz", fixtures))));
  if (exp.list_version !== off.list_version) return; // regenerate with tools/make-parity.mjs after a list update
  for (const c of exp.cases) {
    const got = await off.lookupDomain(c.input).then(strip, (e) => ({ error: e.code }));
    assert.deepEqual(got, c.result, JSON.stringify(c.input));
  }
});
