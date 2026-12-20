// Unit tests against a local mock of the API. Run: node --test
import { test, before, after } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { createHash } from "node:crypto";
import Privatize, { PrivatizeError, RateLimitError, InsufficientCreditError, AuthenticationError, InvalidRequestError, APIConnectionError, APIError, VERSION } from "../src/index.js";

const sha = (s) => createHash("sha256").update(s).digest("hex");
const LISTED = new Map([["scam.example.com", ["scam"]], ["phish.example.org", ["phishing"]]]);
const STAMP = { list_version: "2026-12-14", updated_at: "2026-12-20T14:00:00Z", sources: [{ name: "Test" }] };
const COMPANIES = ["a", "b", "c", "d", "e"].map((id) => ({ id, name: id.toUpperCase(), parent: null, role: "ads", role_label: "Ad network", risk: "high", rated: true, url: `/v1/company/${id}` }));

let server, base, log = [], script = {};
const send = (res, status, body, headers = {}) => {
  res.writeHead(status, { "content-type": status >= 400 ? "application/problem+json" : "application/json", "privatize-request-id": `req_${log.length}`,
    "ratelimit-limit": "100", "ratelimit-remaining": "99", "ratelimit-reset": "42", ...headers });
  res.end(JSON.stringify(body));
};
const problem = (status, code, extra = {}) => ({ type: `https://developer.example/docs/errors#${code}`, title: `Title for ${code}.`, status, code, detail: "Detail.", request_id: `req_p${log.length}`, ...extra });

before(async () => {
  server = createServer(async (req, res) => {
    let body = ""; for await (const c of req) body += c;
    const u = new URL(req.url, "http://x");
    log.push({ method: req.method, path: u.pathname, query: Object.fromEntries(u.searchParams), headers: req.headers, body });
    const queued = script[u.pathname]?.shift();
    if (queued === "drop") return req.socket.destroy();
    if (queued) return send(res, queued.status, queued.body, queued.headers);
    if (u.pathname.startsWith("/v1/domain/")) {
      const host = decodeURIComponent(u.pathname.slice(11));
      return send(res, 200, { object: "domain", host, data_collector: true, kind: "data_collector", lists: ["data_collectors"],
        match: { list: "data_collectors", name: host, match: "exact" }, company: { id: "meta", name: "Meta", parent: null, role: "social", role_label: "Social network", risk: "high", rated: true, url: "/v1/company/meta" }, ...STAMP });
    }
    if (u.pathname === "/v1/domains") { const d = JSON.parse(body).domains; return send(res, 200, { object: "list", count: d.length, counted: d.length, data: d.map((host) => ({ host, kind: "unlisted" })), ...STAMP }); }
    if (u.pathname.startsWith("/v1/check/range/")) {
      const prefix = u.pathname.slice(16);
      const matches = [...LISTED].map(([n, lists]) => [sha(n), lists]).filter(([h]) => h.startsWith(prefix)).map(([h, lists]) => ({ suffix: h.slice(5), lists }));
      matches.push({ suffix: "0".repeat(59), lists: [] }); // padding
      if (script.padTrap) matches.push({ suffix: sha(script.padTrap).slice(5), lists: [] }); // padding that equals a real hash: must be ignored
      return send(res, 200, { object: "hash_range", prefix, hash: "sha256", padded: true, count: matches.length, matches, ...STAMP });
    }
    if (u.pathname === "/v1/companies") {
      const limit = Number(u.searchParams.get("limit") || 100), after = u.searchParams.get("starting_after");
      const start = after ? COMPANIES.findIndex((c) => c.id === after) + 1 : 0;
      const data = COMPANIES.slice(start, start + limit);
      return send(res, 200, { object: "list", data, has_more: start + limit < COMPANIES.length, ...STAMP });
    }
    if (u.pathname === "/v1/check") return send(res, 200, { object: "link_check", host: u.searchParams.get("url"), verdict: "not_listed", match: null, note: "n", ...STAMP });
    send(res, 404, problem(404, "not_found"));
  });
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  base = `http://127.0.0.1:${server.address().port}`;
});
after(() => server.close());
const fresh = (opts = {}) => { log = []; script = {}; return new Privatize({ apiKey: "pvz_test_sk_unit", baseUrl: base, initialRetryDelay: 5, ...opts }); };

test("sends the key, user agent and JSON; exposes request id and rate limits", async () => {
  const c = fresh();
  const d = await c.lookupDomain("graph.facebook.com");
  assert.equal(d.company.name, "Meta");
  assert.equal(d.list_version, "2026-12-14");
  assert.equal(d.requestId, "req_1");
  assert.deepEqual(d.rateLimit, { limit: 100, remaining: 99, reset: 42 });
  assert.equal(JSON.stringify(d).includes("requestId"), false, "extras stay out of JSON");
  assert.equal(log[0].headers.authorization, "Bearer pvz_test_sk_unit");
  assert.equal(log[0].headers["user-agent"], `privatize-js/${VERSION}`);
  assert.equal(c.testMode, true);
});

test("needs a key", () => {
  const saved = process.env.PRIVATIZE_API_KEY; delete process.env.PRIVATIZE_API_KEY;
  try { assert.throws(() => new Privatize(), (e) => e instanceof AuthenticationError && e.isInvalidKey); }
  finally { if (saved !== undefined) process.env.PRIVATIZE_API_KEY = saved; }
});

test("problem+json becomes a PrivatizeError with every field", async () => {
  const c = fresh();
  script["/v1/domain/x.com"] = [{ status: 402, body: problem(402, "insufficient_credit") }];
  const e = await c.lookupDomain("x.com").catch((e) => e);
  assert.ok(e instanceof InsufficientCreditError && e instanceof PrivatizeError);
  assert.equal(e.status, 402);
  assert.equal(e.code, "insufficient_credit");
  assert.equal(e.title, "Title for insufficient_credit.");
  assert.equal(e.detail, "Detail.");
  assert.equal(e.requestId, "req_p0");
  assert.equal(e.docUrl, "https://developer.example/docs/errors#insufficient_credit");
  assert.equal(e.isInsufficientCredit, true);
  assert.equal(e.isRateLimited, false);
  assert.equal(log.length, 1, "4xx other than 429 is never retried");
});

test("invalid key is not retried", async () => {
  const c = fresh();
  script["/v1/domain/x.com"] = [{ status: 401, body: problem(401, "invalid_key") }];
  const e = await c.lookupDomain("x.com").catch((e) => e);
  assert.ok(e instanceof AuthenticationError && e.isInvalidKey);
  assert.equal(log.length, 1);
});

test("a body that isn't JSON still gives a useful error", async () => {
  const c = fresh({ maxRetries: 0 });
  script["/v1/domain/x.com"] = [{ status: 502, body: "<html>", headers: { "content-type": "text/html" } }];
  const e = await c.lookupDomain("x.com").catch((e) => e);
  assert.ok(e instanceof APIError);
  assert.equal(e.code, "http_502");
});

test("retries 500, 502, 503, 504 with backoff, then succeeds", async () => {
  const c = fresh({ maxRetries: 4 });
  script["/v1/domain/x.com"] = [500, 502, 503, 504].map((s) => ({ status: s, body: problem(s, "internal_error") }));
  const d = await c.lookupDomain("x.com");
  assert.equal(d.host, "x.com");
  assert.equal(log.length, 5);
});

test("gives up after maxRetries", async () => {
  const c = fresh({ maxRetries: 2 });
  script["/v1/domain/x.com"] = [1, 2, 3, 4].map(() => ({ status: 503, body: problem(503, "unavailable") }));
  const e = await c.lookupDomain("x.com").catch((e) => e);
  assert.equal(e.status, 503);
  assert.equal(log.length, 3);
});

test("429 honours retry_after in the body and Retry-After in the header", async () => {
  const c = fresh({ initialRetryDelay: 1 });
  script["/v1/domain/x.com"] = [{ status: 429, body: problem(429, "rate_limited", { retry_after: 0.3 }) }, { status: 429, body: problem(429, "rate_limited"), headers: { "retry-after": "1" } }];
  const t0 = Date.now();
  await c.lookupDomain("x.com");
  const waited = Date.now() - t0;
  assert.equal(log.length, 3);
  assert.ok(waited >= 1250, `waited ${waited} ms, expected at least 1.3 s`);
});

test("429 that outlasts the retries is a RateLimitError with retryAfter", async () => {
  const c = fresh({ maxRetries: 0 });
  script["/v1/domain/x.com"] = [{ status: 429, body: problem(429, "rate_limited", { retry_after: 60 }) }];
  const e = await c.lookupDomain("x.com").catch((e) => e);
  assert.ok(e instanceof RateLimitError && e.isRateLimited);
  assert.equal(e.retryAfter, 60);
});

test("network errors are retried", async () => {
  const c = fresh();
  script["/v1/domain/x.com"] = ["drop", "drop"];
  const d = await c.lookupDomain("x.com");
  assert.equal(d.host, "x.com");
  assert.equal(log.length, 3);
});

test("network errors that persist become APIConnectionError", async () => {
  const c = new Privatize({ apiKey: "pvz_test_sk_unit", baseUrl: "http://127.0.0.1:1", maxRetries: 1, initialRetryDelay: 1 });
  const e = await c.lookupDomain("x.com").catch((e) => e);
  assert.ok(e instanceof APIConnectionError);
  assert.equal(e.code, "connection_error");
  assert.equal(e.status, null);
});

test("timeouts become APIConnectionError with code timeout", async () => {
  const slow = createServer(() => {}); // never answers
  await new Promise((r) => slow.listen(0, "127.0.0.1", r));
  const c = new Privatize({ apiKey: "pvz_test_sk_unit", baseUrl: `http://127.0.0.1:${slow.address().port}`, maxRetries: 0, timeout: 100 });
  const e = await c.lookupDomain("x.com").catch((e) => e);
  slow.closeAllConnections(); slow.close();
  assert.equal(e.code, "timeout");
});

test("lookupDomains sends an Idempotency-Key and reuses it on every retry", async () => {
  const c = fresh();
  script["/v1/domains"] = [{ status: 500, body: problem(500, "internal_error") }, "drop"];
  const r = await c.lookupDomains(["a.com", "b.com"]);
  assert.equal(r.count, 2);
  assert.equal(log.length, 3);
  const keys = log.map((l) => l.headers["idempotency-key"]);
  assert.ok(keys[0] && keys[0].length >= 16);
  assert.ok(keys.every((k) => k === keys[0]), "same key on every attempt");
  assert.deepEqual(JSON.parse(log[0].body), { domains: ["a.com", "b.com"] });
  await c.lookupDomains(["a.com"], { idempotencyKey: "mine-1" });
  assert.equal(log.at(-1).headers["idempotency-key"], "mine-1");
});

test("lookupDomains checks the batch size before sending", async () => {
  const c = fresh();
  await assert.rejects(c.lookupDomains([]), (e) => e instanceof InvalidRequestError && e.code === "missing_domains");
  await assert.rejects(c.lookupDomains(Array(1001).fill("a.com")), (e) => e.code === "too_many_domains" && e.status === null);
  assert.equal(log.length, 0);
});

test("checkLinkPrivately: finds a listed parent domain, sends only hash prefixes, with padding", async () => {
  const c = fresh();
  const r = await c.checkLinkPrivately("https://login.a.scam.example.com/pay?x=1");
  assert.deepEqual({ host: r.host, verdict: r.verdict, match: r.match }, { host: "login.a.scam.example.com", verdict: "listed", match: { name: "scam.example.com", match: "domain", lists: ["scam"] } });
  assert.equal(r.object, "link_check");
  assert.equal(r.list_version, "2026-12-14");
  assert.ok(r.requestId);
  for (const l of log) {
    assert.match(l.path, /^\/v1\/check\/range\/[0-9a-f]{5}$/);
    assert.equal(l.headers["privatize-padding"], "true");
    assert.ok(!JSON.stringify(l).includes("example.com"), "the link never leaves this machine");
  }
  assert.equal(log.length, 3, "stops at the first (most specific) listed name");
});

test("checkLinkPrivately: exact match, not listed, and padding is never a match", async () => {
  const c = fresh();
  const exact = await c.checkLinkPrivately("phish.example.org");
  assert.deepEqual(exact.match, { name: "phish.example.org", match: "exact", lists: ["phishing"] });
  log = []; script = { padTrap: "clean.example.net" };
  const clean = await c.checkLinkPrivately("https://clean.example.net/");
  assert.equal(clean.verdict, "not_listed");
  assert.equal(clean.match, null);
  assert.equal(log.length, 2);
  await assert.rejects(c.checkLinkPrivately("not a link"), (e) => e.code === "invalid_url");
});

test("listCompanies: one page, or every company with for await", async () => {
  const c = fresh();
  const page = await c.listCompanies({ limit: 2, role: "ads" });
  assert.deepEqual(page.data.map((x) => x.id), ["a", "b"]);
  assert.equal(page.has_more, true);
  assert.equal(log[0].query.role, "ads");
  log = [];
  const ids = [];
  for await (const co of c.listCompanies({ limit: 2 })) ids.push(co.id);
  assert.deepEqual(ids, ["a", "b", "c", "d", "e"]);
  assert.deepEqual(log.map((l) => l.query.starting_after ?? null), [null, "b", "d"]);
  assert.deepEqual((await c.listCompanies({ limit: 2 }).autoPagingToArray({ limit: 3 })).map((x) => x.id), ["a", "b", "c"]);
});

test("checkLink sends the link as a query parameter", async () => {
  const c = fresh();
  const r = await c.checkLink("https://example.com/a b");
  assert.equal(r.verdict, "not_listed");
  assert.equal(log[0].query.url, "https://example.com/a b");
});
