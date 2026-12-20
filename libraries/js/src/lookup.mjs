// Vendored from lists/lib/lookup.mjs (code unchanged; test/vendored.test.js checks it still matches).
// Privatize lookup: which company is behind an address, and which lists name it.
// The same code answers on the API, in the offline snapshot (libraries, CLI port, MCP) and in tests.
// MIT License. No dependencies.

export const LIST = { collectorExact: 1, collectorDomain: 2, scam: 4, adult: 8, gambling: 16 };

/** Lower-cases, strips a trailing dot, a port, a scheme and a path; returns null for anything that isn't a hostname. */
export function normalizeHost(input) {
  if (typeof input !== "string") return null;
  let s = input.trim().toLowerCase();
  if (!s) return null;
  if (s.includes("://")) {
    try { s = new URL(s).hostname; } catch { return null; }
  } else {
    s = s.split("/")[0].split("?")[0].split("#")[0];
    if (s.includes("@")) s = s.slice(s.lastIndexOf("@") + 1);
    if (/^\[.*\]/.test(s)) return null;           // IPv6 literal
    s = s.replace(/:\d+$/, "");
  }
  s = s.replace(/\.$/, "");
  if (s.startsWith("*.")) s = s.slice(2);
  if (s.length < 1 || s.length > 253) return null;
  // Internationalised names: let the URL parser give the punycode form.
  if (/[^\x00-\x7f]/.test(s)) {
    try { s = new URL("http://" + s).hostname; } catch { return null; }
  }
  if (!/^[a-z0-9_]([a-z0-9_-]{0,62})(\.[a-z0-9_]([a-z0-9_-]{0,62}))*$/.test(s)) return null;
  return s;
}

export function isIP(host) { return /^\d{1,3}(\.\d{1,3}){3}$/.test(host); }

/** The host and each parent domain above it, most specific first, never a bare top-level name. */
export function suffixes(host) {
  const labels = host.split(".");
  const out = [];
  for (let i = 0; i < labels.length - 1; i++) out.push(labels.slice(i).join("."));
  if (labels.length === 1) out.push(host);
  return out;
}

/** The part of a host someone registered ("ads.example.co.uk" → "example.co.uk"), with a short list of shared endings. */
export function registrable(host, sharedEndings) {
  const labels = host.split(".");
  // Shared endings have two or three labels ("co.jp", "s3.amazonaws.com"): keep one label more than the longest match.
  for (let n = Math.min(3, labels.length - 1); n >= 2; n--) {
    if (sharedEndings.has(labels.slice(-n).join("."))) return labels.slice(-(n + 1)).join(".");
  }
  return labels.slice(-2).join(".");
}

/**
 * Looks one host up. `get(name)` returns the index entry for a name ({ l: list bits, c: company id }) or undefined,
 * and may be async. `meta` holds { companies: Map(id → company), roles, sharedEndings: Set, protected: Set }.
 */
export async function resolve(input, get, meta) {
  const host = normalizeHost(input);
  if (!host) return { error: "invalid_host" };
  const result = { host, data_collector: false, kind: "unlisted", lists: [], match: null, company: null };
  if (isIP(host)) return result;
  if (meta.protected?.has(host)) { result.kind = "protected"; return result; }

  let companyId = null, companyRule = null;
  for (const name of suffixes(host)) {
    const e = await get(name);
    if (!e) continue;
    const bits = e.l || 0;
    const exact = name === host;
    if ((bits & LIST.collectorExact) && exact) addList(result, "data_collectors", name, "exact");
    if (bits & LIST.collectorDomain) addList(result, "data_collectors", name, exact ? "exact" : "domain");
    if (bits & LIST.scam) addList(result, "scam", name, exact ? "exact" : "domain");
    if (bits & LIST.adult) addList(result, "adult", name, exact ? "exact" : "domain");
    if (bits & LIST.gambling) addList(result, "gambling", name, exact ? "exact" : "domain");
    if (e.c && !companyId) { companyId = e.c; companyRule = name; }
  }

  const company = companyId ? meta.companies.get(companyId) : null;
  if (company) {
    result.company = summary(company, meta);
    result.company_match = { name: companyRule, match: companyRule === host ? "exact" : "domain" };
  }
  const inCollectors = result.lists.includes("data_collectors");
  result.data_collector = inCollectors || Boolean(company?.data_collector);
  if (!result.company && (inCollectors || result.lists.length)) {
    const name = registrable(host, meta.sharedEndings);
    const role = result.lists.includes("scam") ? "scam" : "other";
    result.company = { id: null, name, role, role_label: meta.roles[role].label, risk: meta.roles[role].risk, rated: false };
  }
  result.kind = result.lists.includes("scam") ? "scam"
    : result.data_collector ? "data_collector"
    : result.lists.includes("adult") ? "adult"
    : result.lists.includes("gambling") ? "gambling"
    : company ? "service" : "unlisted";
  return result;
}

function addList(result, list, name, match) {
  if (!result.lists.includes(list)) result.lists.push(list);
  if (!result.match) result.match = { list, name, match };
}

export function summary(c, meta) {
  const role = meta.roles[c.role] ?? meta.roles.other;
  return { id: c.id, name: c.name, parent: c.parent, role: c.role, role_label: role.label, risk: role.risk,
           rated: role.risk !== null, url: `/v1/company/${c.id}` };
}

/** A full company record for /v1/company/{id}. */
export function profile(c, meta) {
  const role = meta.roles[c.role] ?? meta.roles.other;
  return { id: c.id, name: c.name, parent: c.parent, data_collector: c.data_collector, role: c.role,
           role_label: role.label, risk: role.risk, rated: role.risk !== null, does: role.does, typically_collects: role.collects,
           domains: c.domains, sdks: c.sdks ?? [] };
}

/** SHA-256 of a string as lower-case hex (Web Crypto: works in Workers, browsers, Node 18+, Deno, Bun). */
export async function sha256hex(text) {
  const buf = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  return [...new Uint8Array(buf)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

/**
 * The names a link check hashes for one link: the host and each parent domain (most specific first). A client sends
 * the first 5 hex characters of one hash, gets back every full hash that starts with them, and compares locally, so
 * the server never sees the link.
 */
export function linkCandidates(url) {
  const host = normalizeHost(url);
  return host ? suffixes(host) : [];
}

/** The shard (00–ff) holding a name in the API's index: the first two hex characters of its SHA-256. */
export async function shardOf(name) { return (await sha256hex(name)).slice(0, 2); }

/** Turns a parsed offline snapshot (privatize-snapshot.json) into { get, meta } for resolve(). */
export function fromSnapshot(snap) {
  const bits = { "data-collectors-exact": LIST.collectorExact, "data-collectors": LIST.collectorDomain, scam: LIST.scam,
                 adult: LIST.adult, gambling: LIST.gambling };
  const index = new Map();
  const entry = (n) => { let e = index.get(n); if (!e) { e = {}; index.set(n, e); } return e; };
  for (const [name, list] of Object.entries(snap.lists)) for (const n of list) { const e = entry(n); e.l = (e.l || 0) | bits[name]; }
  for (const c of snap.companies) for (const d of c.domains) entry(d).c = c.id;
  const meta = { companies: new Map(snap.companies.map((c) => [c.id, c])), roles: snap.roles,
                 sharedEndings: new Set(snap.shared_endings), protected: new Set(snap.protected),
                 list_version: snap.list_version, updated_at: snap.updated_at, sources: snap.sources };
  return { get: (n) => index.get(n), meta, lookup: (host) => resolve(host, (n) => index.get(n), meta) };
}
