// Privatize MCP server over stdio: newline-delimited JSON-RPC 2.0 on stdin/stdout, logs on stderr only.
// Lookups and company profiles answer offline from the bundled snapshot; with PRIVATIZE_API_KEY they ask the API.
// check_link always uses the private hash-prefix range check, so Privatize can't see the link.
// Never logs what anyone looked up or checked. MIT License. Copyright 2026 The Okay Company.

import fs from "node:fs";
import path from "node:path";
import zlib from "node:zlib";
import readline from "node:readline";
import { fileURLToPath } from "node:url";
import { fromSnapshot, profile, summary, sha256hex, linkCandidates, normalizeHost } from "./lookup.mjs";
import { TOOLS, PROTOCOL_VERSIONS } from "./tools.mjs";
import { HOSTS } from "./hosts.mjs";

const HERE = path.dirname(fileURLToPath(import.meta.url));
export const VERSION = JSON.parse(fs.readFileSync(path.join(HERE, "../package.json"), "utf8")).version;
const MAX_BATCH = 1000;

class ToolError extends Error {
  constructor(title, detail) { super(title); this.title = title; this.detail = detail || null; }
}

// ---------------------------------------------------------------------------------------------------------------
// Offline: the bundled snapshot.

let offline = null;
function loadOffline(file = path.join(HERE, "../data/privatize-snapshot.json.gz")) {
  if (!offline) {
    const snap = JSON.parse(zlib.gunzipSync(fs.readFileSync(file)));
    const db = fromSnapshot(snap);
    offline = { db, meta: db.meta, stamp: { list_version: snap.list_version, updated_at: snap.updated_at, sources: snap.sources } };
  }
  return offline;
}
const stamped = (body, stamp) => ({ ...body, list_version: stamp.list_version, updated_at: stamp.updated_at, sources: stamp.sources });

const offlineTools = {
  async lookup_domain({ host }) {
    const o = loadOffline();
    const r = await o.db.lookup(String(host ?? ""));
    if (r.error) throw new ToolError("That isn't a domain or hostname.");
    return stamped(r, o.stamp);
  },
  async lookup_domains({ hosts }) {
    const o = loadOffline();
    const list = [...new Set((Array.isArray(hosts) ? hosts : []).map(String))].slice(0, MAX_BATCH);
    const data = [];
    for (const h of list) data.push(await o.db.lookup(h));
    return stamped({ data }, o.stamp);
  },
  async get_company({ id }) {
    const o = loadOffline();
    const c = o.meta.companies.get(String(id ?? ""));
    if (!c) throw new ToolError("No company with that id.", "List them with search_companies.");
    return stamped(profile(c, o.meta), o.stamp);
  },
  async search_companies({ q, role }) {
    const o = loadOffline();
    let all = [...o.meta.companies.values()];
    if (role) all = all.filter((c) => c.role === role);
    if (q) { const t = String(q).toLowerCase(); all = all.filter((c) => c.name.toLowerCase().includes(t) || c.id.includes(t) || c.domains.some((d) => d.includes(t))); }
    all.sort((a, b) => a.id.localeCompare(b.id));
    return stamped({ data: all.slice(0, 25).map((c) => summary(c, o.meta)) }, o.stamp);
  },
};

// ---------------------------------------------------------------------------------------------------------------
// Online: the Privatize API.

async function api(cfg, method, p, body, headers = {}) {
  let res;
  try {
    res = await fetch(cfg.base.replace(/\/+$/, "") + p, {
      method, body: body ? JSON.stringify(body) : undefined,
      headers: { authorization: `Bearer ${cfg.key}`, "user-agent": `privatize-mcp/${VERSION}`, accept: "application/json",
                 ...(body ? { "content-type": "application/json" } : {}), ...headers },
      signal: AbortSignal.timeout(15000),
    });
  } catch (e) {
    throw new ToolError("Couldn't reach the Privatize API.", e.cause?.code || e.name);
  }
  const text = await res.text();
  let j = null; try { j = JSON.parse(text); } catch { /* not JSON */ }
  if (!res.ok) throw new ToolError(j?.title || `The Privatize API answered ${res.status}.`, j?.detail || null);
  if (!j) throw new ToolError("The Privatize API sent an answer this server couldn't read.");
  return j;
}
const pick = (j, extra) => ({ ...extra, list_version: j.list_version, updated_at: j.updated_at, sources: j.sources });
const withoutObject = ({ object, ...rest }) => rest;

const onlineTools = (cfg) => ({
  async lookup_domain({ host }) {
    const h = String(host ?? "");
    if (!normalizeHost(h)) throw new ToolError("That isn't a domain or hostname.");
    return withoutObject(await api(cfg, "GET", `/v1/domain/${encodeURIComponent(h)}`));
  },
  async lookup_domains({ hosts }) {
    const list = [...new Set((Array.isArray(hosts) ? hosts : []).map(String))].slice(0, MAX_BATCH);
    if (!list.length) return stamped({ data: [] }, loadOffline().stamp);
    const j = await api(cfg, "POST", "/v1/domains", { domains: list });
    return pick(j, { data: j.data });
  },
  async get_company({ id }) {
    const s = String(id ?? "");
    if (!/^[a-z0-9-]+$/.test(s)) throw new ToolError("No company with that id.", "List them with search_companies.");
    return withoutObject(await api(cfg, "GET", `/v1/company/${s}`));
  },
  async search_companies({ q, role }) {
    const qs = new URLSearchParams({ limit: "25" });
    if (q) qs.set("q", String(q));
    if (role) qs.set("role", String(role));
    const j = await api(cfg, "GET", `/v1/companies?${qs}`);
    return pick(j, { data: j.data });
  },
});

/** The private link check: hash the host and each parent domain, ask for 5-hex prefixes, compare here. */
async function checkLink(cfg, { url }) {
  if (!cfg.key) {
    throw new ToolError("Link checks need a Privatize API key.",
      `Set PRIVATIZE_API_KEY in this server's settings. Free each month: 10,000 link checks, no card (${HOSTS.dashboard}). Privatize can't see the link: only 5 characters of a hash leave this computer.`);
  }
  const names = linkCandidates(String(url ?? ""));
  if (!names.length) throw new ToolError("That isn't a link we can check.");
  const hashes = await Promise.all(names.map(sha256hex));
  const listed = new Map();
  let last = null;
  for (const prefix of [...new Set(hashes.map((h) => h.slice(0, 5)))]) {
    last = await api(cfg, "GET", `/v1/check/range/${prefix}`, null, { "privatize-padding": "true" });
    for (const m of last.matches || []) if (m.lists?.length) listed.set(prefix + m.suffix, m.lists);
  }
  let match = null;
  for (let i = 0; i < names.length; i++) {
    const lists = listed.get(hashes[i]);
    if (lists) { match = { name: names[i], match: i === 0 ? "exact" : "domain", lists }; break; }
  }
  return { host: names[0], verdict: match ? "listed" : "not_listed", match,
           list_version: last.list_version, updated_at: last.updated_at, sources: last.sources };
}

// ---------------------------------------------------------------------------------------------------------------
// JSON-RPC

export function config(env = process.env) {
  const key = (env.PRIVATIZE_API_KEY || "").trim() || null;
  const lookupsOffline = !key || (env.PRIVATIZE_LOOKUPS || "").toLowerCase() === "offline";
  return { key, base: env.PRIVATIZE_API_BASE || HOSTS.api, lookupsOffline };
}

export function createHandler(cfg = config()) {
  const lookups = cfg.lookupsOffline ? offlineTools : onlineTools(cfg);
  const run = (name, args) => (name === "check_link" ? checkLink(cfg, args) : lookups[name](args));
  const mode = cfg.lookupsOffline ? "Lookups answer offline from a bundled copy of the lists." : "Lookups ask the Privatize API.";

  async function one(msg) {
    if (!msg || typeof msg !== "object" || msg.jsonrpc !== "2.0" || typeof msg.method !== "string") {
      if (msg && typeof msg === "object" && msg.id !== undefined && !("method" in msg)) return null; // a response to us: ignore
      return rpcError(msg?.id ?? null, -32600, "Invalid request");
    }
    const { id, method } = msg;
    const params = msg.params && typeof msg.params === "object" ? msg.params : {};
    if (id === undefined) return null; // notifications/initialized, notifications/cancelled …
    switch (method) {
      case "initialize": {
        const v = PROTOCOL_VERSIONS.includes(params.protocolVersion) ? params.protocolVersion : PROTOCOL_VERSIONS[0];
        return ok(id, { protocolVersion: v, capabilities: { tools: { listChanged: false } },
          serverInfo: { name: "privatize", title: "Privatize", version: VERSION },
          instructions: "Use lookup_domain to name the company behind an address, check_link before opening an unfamiliar link, and get_company for a company's profile. Answers are about kinds of service, based on public lists; say so when you relay them. " + mode });
      }
      case "ping": return ok(id, {});
      case "tools/list": return ok(id, { tools: TOOLS });
      case "tools/call": {
        const tool = TOOLS.find((t) => t.name === params.name);
        if (!tool) return rpcError(id, -32602, `Unknown tool: ${params.name}`);
        const args = params.arguments && typeof params.arguments === "object" ? params.arguments : {};
        try {
          const result = await run(tool.name, args);
          return ok(id, { content: [{ type: "text", text: JSON.stringify(result, null, 2) }], structuredContent: result, isError: false });
        } catch (e) {
          if (e instanceof ToolError) return ok(id, { content: [{ type: "text", text: `${e.title}${e.detail ? " " + e.detail : ""}` }], isError: true });
          log(`tool error: ${e.message}`);
          return rpcError(id, -32603, "Internal error");
        }
      }
      default: return rpcError(id, -32601, `Method not found: ${method}`);
    }
  }

  return async function handle(body) {
    if (Array.isArray(body)) {
      if (!body.length) return rpcError(null, -32600, "Invalid request");
      const out = (await Promise.all(body.map(one))).filter(Boolean);
      return out.length ? out : null;
    }
    return one(body);
  };
}

const ok = (id, result) => ({ jsonrpc: "2.0", id, result });
const rpcError = (id, code, message) => ({ jsonrpc: "2.0", id, error: { code, message } });
const log = (s) => process.stderr.write(`privatize-mcp: ${s}\n`);

/** Runs the server on stdin/stdout until stdin closes. */
export function serve(cfg = config(), input = process.stdin, output = process.stdout) {
  const handle = createHandler(cfg);
  log(`${VERSION} ready. ${cfg.lookupsOffline ? "Lookups offline" : `Lookups online (${cfg.base})`}; link checks ${cfg.key ? "private range check" : "need PRIVATIZE_API_KEY"}.`);
  const rl = readline.createInterface({ input, crlfDelay: Infinity });
  const pending = new Set();
  rl.on("line", (line) => {
    if (!line.trim()) return;
    let msg;
    try { msg = JSON.parse(line); } catch { output.write(JSON.stringify(rpcError(null, -32700, "Parse error")) + "\n"); return; }
    const p = handle(msg).then((out) => { if (out) output.write(JSON.stringify(out) + "\n"); })
      .catch((e) => log(`error: ${e.message}`)).finally(() => pending.delete(p));
    pending.add(p);
  });
  rl.on("close", async () => { await Promise.all(pending); process.exit(0); });
}
