// Spawns the server and talks to it over stdio, offline and (when the local API runs) online. Also checks the
// remote endpoint at /mcp on the local API gives the same tools and answers.
// Local API: PRIVATIZE_TEST_API (default http://localhost:8917), with the public docs demo key.
import { test, before, after } from "node:test";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { TOOLS } from "../lib/tools.mjs";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const BIN = path.join(HERE, "../bin/privatize-mcp.mjs");
const LOCAL_API = process.env.PRIVATIZE_TEST_API || "http://localhost:8917";
const DEMO_KEY = "pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01";
const SCAM_HOST = "0-38.com"; // on the public scam list the hourly feed is built from

function startServer(env = {}) {
  const env2 = { ...process.env, ...env };
  for (const k of ["PRIVATIZE_API_KEY", "PRIVATIZE_API_BASE", "PRIVATIZE_LOOKUPS"]) if (!(k in env)) delete env2[k];
  const child = spawn(process.execPath, [BIN], { env: env2, stdio: ["pipe", "pipe", "pipe"] });
  const waiting = new Map();
  const stray = [];
  let buf = "", stderr = "";
  child.stdout.on("data", (d) => {
    buf += d;
    let i;
    while ((i = buf.indexOf("\n")) >= 0) {
      const line = buf.slice(0, i); buf = buf.slice(i + 1);
      const msg = JSON.parse(line); // every stdout line must be JSON: logs go to stderr
      const w = waiting.get(msg.id);
      if (w) { waiting.delete(msg.id); w(msg); } else stray.push(msg);
    }
  });
  child.stderr.on("data", (d) => { stderr += d; });
  let next = 1;
  return {
    child, stray, get stderr() { return stderr; },
    request(method, params) {
      const id = next++;
      child.stdin.write(JSON.stringify({ jsonrpc: "2.0", id, method, params }) + "\n");
      return new Promise((res, rej) => { waiting.set(id, res); setTimeout(() => rej(new Error(`timeout: ${method}`)), 20000); });
    },
    notify(method, params) { child.stdin.write(JSON.stringify({ jsonrpc: "2.0", method, params }) + "\n"); },
    raw(line) { child.stdin.write(line + "\n"); },
    stop() { child.stdin.end(); return new Promise((r) => child.on("exit", r)); },
  };
}
const call = (s, name, args) => s.request("tools/call", { name, arguments: args });

async function apiUp() {
  try { return (await fetch(LOCAL_API + "/v1/health", { signal: AbortSignal.timeout(2000) })).ok; } catch { return false; }
}
const rateLimited = (r) => r.result?.isError && /too many|rate|limit/i.test(r.result.content[0].text);

let offlineLookup = null;

test("offline: a full session over stdio", async () => {
  const s = startServer();
  try {
    const init = await s.request("initialize", { protocolVersion: "2025-11-25", capabilities: {}, clientInfo: { name: "test", version: "0" } });
    assert.equal(init.result.protocolVersion, "2025-11-25");
    assert.equal(init.result.serverInfo.name, "privatize");
    assert.deepEqual(init.result.capabilities, { tools: { listChanged: false } });
    s.notify("notifications/initialized");

    const old = await s.request("initialize", { protocolVersion: "2025-03-26" });
    assert.equal(old.result.protocolVersion, "2025-03-26");
    const unknown = await s.request("initialize", { protocolVersion: "1999-01-01" });
    assert.equal(unknown.result.protocolVersion, "2025-11-25");

    assert.deepEqual((await s.request("ping")).result, {});

    const list = await s.request("tools/list", {});
    assert.deepEqual(list.result.tools.map((t) => t.name), ["lookup_domain", "lookup_domains", "check_link", "get_company", "search_companies"]);
    assert.match(list.result.tools.find((t) => t.name === "check_link").description, /Privatize can't see the link/);

    const r = await call(s, "lookup_domain", { host: "graph.facebook.com" });
    assert.equal(r.result.isError, false);
    const sc = r.result.structuredContent;
    assert.equal(sc.company.name, "Meta");
    assert.equal(sc.kind, "data_collector");
    assert.ok(sc.list_version && sc.updated_at && sc.sources.length);
    assert.deepEqual(JSON.parse(r.result.content[0].text), sc);
    offlineLookup = sc;

    const many = await call(s, "lookup_domains", { hosts: ["app.appsflyer.com", "example.com", "app.appsflyer.com"] });
    assert.deepEqual(many.result.structuredContent.data.map((d) => d.kind), ["data_collector", "unlisted"]);

    const co = await call(s, "get_company", { id: "appsflyer" });
    assert.equal(co.result.structuredContent.name, "AppsFlyer");
    assert.ok(co.result.structuredContent.typically_collects.length);
    const none = await call(s, "get_company", { id: "nope" });
    assert.equal(none.result.isError, true);

    const found = await call(s, "search_companies", { q: "hot" });
    assert.deepEqual(found.result.structuredContent.data.map((c) => c.id), ["hotjar"]);
    const ads = await call(s, "search_companies", { role: "ads" });
    assert.ok(ads.result.structuredContent.data.every((c) => c.role === "ads"));

    const bad = await call(s, "lookup_domain", { host: "not a host" });
    assert.equal(bad.result.isError, true);
    assert.match(bad.result.content[0].text, /isn't a domain/);

    const link = await call(s, "check_link", { url: "https://example.com" });
    assert.equal(link.result.isError, true);
    assert.match(link.result.content[0].text, /PRIVATIZE_API_KEY/);

    assert.equal((await call(s, "no_such_tool", {})).error.code, -32602);
    assert.equal((await s.request("resources/list")).error.code, -32601);
    s.raw("{not json");
    await new Promise((r) => setTimeout(r, 100));
    assert.equal(s.stray.at(-1).error.code, -32700);
    assert.ok(!s.stderr.includes("graph.facebook.com"), "never logs what was looked up");
  } finally { await s.stop(); }
});

test("online: lookups through the local API, and a private range check", async (t) => {
  if (!(await apiUp())) return t.skip(`no API at ${LOCAL_API}`);
  const s = startServer({ PRIVATIZE_API_KEY: DEMO_KEY, PRIVATIZE_API_BASE: LOCAL_API });
  try {
    await s.request("initialize", { protocolVersion: "2025-06-18" });
    const r = await call(s, "lookup_domain", { host: "graph.facebook.com" });
    if (rateLimited(r)) return t.skip("demo key rate limit: run again in a minute");
    assert.equal(r.result.isError, false, r.result.content[0].text);
    assert.equal(r.result.structuredContent.company.name, "Meta");
    assert.equal(r.result.structuredContent.object, undefined);

    const listed = await call(s, "check_link", { url: `https://login.${SCAM_HOST}/verify` });
    if (rateLimited(listed)) return t.skip("demo key rate limit");
    assert.equal(listed.result.isError, false, listed.result.content[0].text);
    assert.equal(listed.result.structuredContent.verdict, "listed");
    assert.equal(listed.result.structuredContent.match.name, SCAM_HOST);
    assert.equal(listed.result.structuredContent.match.match, "domain");
    assert.ok(listed.result.structuredContent.list_version);

    const clean = await call(s, "check_link", { url: "https://example.com/" });
    if (rateLimited(clean)) return t.skip("demo key rate limit");
    assert.equal(clean.result.structuredContent.verdict, "not_listed");
    assert.ok(!s.stderr.includes(SCAM_HOST), "never logs what was checked");
  } finally { await s.stop(); }
});

test("remote: POST /mcp on the local API gives the same tools and answers", async (t) => {
  if (!(await apiUp())) return t.skip(`no API at ${LOCAL_API}`);
  const post = async (body) => {
    const res = await fetch(LOCAL_API + "/mcp", { method: "POST", body: JSON.stringify(body),
      headers: { authorization: `Bearer ${DEMO_KEY}`, "content-type": "application/json", accept: "application/json, text/event-stream" } });
    return { status: res.status, body: res.status === 202 ? null : await res.json() };
  };
  const init = await post({ jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2025-11-25", capabilities: {} } });
  if (init.status === 429) return t.skip("demo key rate limit");
  assert.equal(init.status, 200);
  assert.equal(init.body.result.protocolVersion, "2025-11-25");
  const list = await post({ jsonrpc: "2.0", id: 2, method: "tools/list" });
  if (list.status === 429) return t.skip("demo key rate limit");
  const remote = list.body.result.tools;
  assert.deepEqual(remote.map((x) => x.name), TOOLS.map((x) => x.name));
  for (const tool of TOOLS) {
    const r = remote.find((x) => x.name === tool.name);
    assert.deepEqual(r.inputSchema, tool.inputSchema);
    assert.deepEqual(r.annotations, tool.annotations);
    assert.equal(r.title, tool.title);
    assert.ok(tool.description.startsWith(r.description), `${tool.name} description`);
  }
  const res = await post({ jsonrpc: "2.0", id: 3, method: "tools/call", params: { name: "lookup_domain", arguments: { host: "graph.facebook.com" } } });
  if (res.status === 429) return t.skip("demo key rate limit");
  assert.equal(res.body.result.isError, false);
  assert.equal(res.body.result.structuredContent.company.name, "Meta");
  if (offlineLookup && offlineLookup.list_version === res.body.result.structuredContent.list_version) {
    assert.deepEqual(res.body.result.structuredContent, offlineLookup, "offline and remote answers match");
  }
});
