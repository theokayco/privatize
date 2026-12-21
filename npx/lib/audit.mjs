// Privatize detection core: finds data collectors in a project or in the lines a pull request adds.
// Used by `npx @privatize/cli audit` and by the privatize/scan-action GitHub Action (a copy kept in step by
// scan-action/tools/sync.mjs). Offline: the answers come from the bundled snapshot and sdks.json.
// MIT License. Copyright 2026 The Okay Company. No dependencies.

import fs from "node:fs";
import path from "node:path";
import zlib from "node:zlib";
import { fromSnapshot, normalizeHost, registrable } from "./lookup.mjs";

// ---------------------------------------------------------------------------------------------------------------
// Data

/** Loads the bundled snapshot and SDK map from a folder holding privatize-snapshot.json.gz and sdks.json. */
export function loadData(dataDir) {
  const snap = JSON.parse(zlib.gunzipSync(fs.readFileSync(path.join(dataDir, "privatize-snapshot.json.gz"))));
  const sdks = JSON.parse(fs.readFileSync(path.join(dataDir, "sdks.json"), "utf8"));
  const db = fromSnapshot(snap);
  return { db, meta: db.meta, sdks, sdkIndex: buildSdkIndex(sdks),
           stamp: { list_version: snap.list_version, updated_at: snap.updated_at, sources: snap.sources } };
}

// ---------------------------------------------------------------------------------------------------------------
// Dependency files

const LOCKFILES = new Set(["package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock",
  "Podfile.lock", "Package.resolved"]);

/** Which parser reads a dependency file, or null if the file isn't one. */
export function dependencyKind(file) {
  const base = path.posix.basename(file.replace(/\\/g, "/"));
  if (base === "package.json") return "npm";
  if (base === "package-lock.json" || base === "npm-shrinkwrap.json" || base === "bun.lock") return "npm-lock";
  if (base === "yarn.lock") return "yarn-lock";
  if (base === "pnpm-lock.yaml") return "pnpm-lock";
  if (base === "Podfile") return "podfile";
  if (base === "Podfile.lock") return "podfile-lock";
  if (base === "Package.resolved" || base === "Package.swift") return "swiftpm";
  if (base === "build.gradle" || base === "build.gradle.kts") return "gradle";
  if (base === "libs.versions.toml") return "gradle";
  if (/^requirements.*\.txt$/.test(base)) return "pip";
  if (base === "pyproject.toml" || base === "Pipfile") return "pyproject";
  if (base === "pubspec.yaml") return "pub";
  return null;
}

export const isLockfile = (file) => LOCKFILES.has(path.posix.basename(file.replace(/\\/g, "/")));

const ECOSYSTEM = { npm: "npm", "npm-lock": "npm", "yarn-lock": "npm", "pnpm-lock": "npm", podfile: "cocoapods",
  "podfile-lock": "cocoapods", swiftpm: "swiftpm", gradle: "gradle", pip: "pypi", pyproject: "pypi", pub: "pub" };

const norm = {
  npm: (s) => s.toLowerCase(),
  cocoapods: (s) => s.toLowerCase(),
  swiftpm: (s) => s.toLowerCase().replace(/^[a-z+]+:\/\//, "").replace(/^git@([^:]+):/, "$1/").replace(/\.git$/, "").replace(/\/+$/, ""),
  gradle: (s) => s.toLowerCase(),
  pypi: (s) => s.toLowerCase().replace(/[-_.]+/g, "-"),
  pub: (s) => s.toLowerCase(),
};

/** ecosystem → Map(normalized package name → { sdk, maybe }). */
export function buildSdkIndex(sdks) {
  const idx = {};
  for (const eco of Object.keys(norm)) idx[eco] = new Map();
  for (const sdk of sdks.sdks) {
    for (const eco of Object.keys(norm)) {
      for (const name of sdk[eco] || []) idx[eco].set(norm[eco](name), { sdk, maybe: false });
      for (const name of sdk[eco + "_maybe"] || []) if (!idx[eco].has(norm[eco](name))) idx[eco].set(norm[eco](name), { sdk, maybe: true });
    }
  }
  return idx;
}

const NPM_NAME = String.raw`(?:@[a-z0-9][\w.-]*\/)?[a-z0-9][\w.-]*`;
const PARSERS = {
  // Every "name": "range" on the line, not only the first: a package.json may keep them all on one line.
  npm: (t) => matchAll(t, new RegExp(String.raw`"(${NPM_NAME})"\s*:\s*"`, "gi")),
  "npm-lock": (t) => matchAll(t, new RegExp(String.raw`"(?:[^"]*\/)?node_modules\/(${NPM_NAME})"\s*:`, "gi"))
    .concat(matchAll(t, new RegExp(String.raw`"(${NPM_NAME})"\s*:\s*[{\[]`, "gi"))),
  "yarn-lock": (t) => t.split(/,\s*/).flatMap((part) => match1(part, new RegExp(String.raw`^"?(${NPM_NAME})@`, "i"))),
  "pnpm-lock": (t) => match1(t, new RegExp(String.raw`^\s+['"]?\/?(${NPM_NAME})(?:@[^\s'":]*)?['"]?:`, "i")),
  podfile: (t) => match1(t, /^\s*pod\s+['"]([^'"]+)['"]/),
  "podfile-lock": (t) => match1(t, /^\s*-\s+"?([A-Za-z0-9_+.\-]+(?:\/[A-Za-z0-9_+.\-]+)*)(?:\s+\(|"?\s*:?\s*$)/),
  swiftpm: (t) => [...t.matchAll(/((?:https?|ssh|git):\/\/[^\s"'),]+|git@[^\s"'),]+)/g)].map((m) => m[1]),
  gradle: (t) => /^\s*\/\//.test(t) ? [] : [ // a commented-out line isn't a dependency
    ...[...t.matchAll(/['"]([A-Za-z0-9_.\-]+):([A-Za-z0-9_.\-]+)(?::[^'"]*)?['"]/g)].map((m) => `${m[1]}:${m[2]}`),
    ...[...t.matchAll(/group\s*[:=]\s*['"]([^'"]+)['"]\s*,\s*name\s*[:=]\s*['"]([^'"]+)['"]/g)].map((m) => `${m[1]}:${m[2]}`),
  ],
  pip: (t) => /^\s*[-#]/.test(t) ? [] : match1(t, /^\s*([A-Za-z0-9][A-Za-z0-9._\-]*)\s*(?:\[[^\]]*\])?\s*(?:[=<>!~;@]|$)/),
  pyproject: (t) => /^\s*#/.test(t) ? [] : [
    ...[...t.matchAll(/["']([A-Za-z0-9][A-Za-z0-9._\-]*)\s*(?:\[[^\]]*\])?\s*(?:[=<>!~;@ ][^"']*)?["']/g)].map((m) => m[1]),
    ...match1(t, /^\s*([A-Za-z0-9][A-Za-z0-9._\-]*)\s*=\s*["'{]/),
  ],
  pub: (t) => match1(t, /^\s{2,}([a-z0-9_]+)\s*:/),
};
function matchAll(text, re) { return [...text.matchAll(re)].map((m) => m[1]); }
function match1(text, re) { const m = text.match(re); return m ? [m[1]] : []; }

/** Tracking SDKs named in some lines of one dependency file. lines: [{ line, text }]. */
export function sdkHits(file, lines, sdkIndex) {
  const kind = dependencyKind(file);
  if (!kind) return [];
  const eco = ECOSYSTEM[kind];
  const out = [];
  for (const { line, text } of lines) {
    for (const raw of PARSERS[kind](text)) {
      const n = norm[eco](raw);
      let hit = sdkIndex[eco].get(n);
      if (!hit && eco === "cocoapods" && n.includes("/")) hit = sdkIndex[eco].get(n.split("/")[0]);
      if (hit) out.push({ sdk: hit.sdk, maybe: hit.maybe, package: raw, file, line });
    }
  }
  return out;
}

// ---------------------------------------------------------------------------------------------------------------
// Hosts in source

const DOC_EXT = new Set([".md", ".mdx", ".markdown", ".rst", ".adoc", ".txt"]);
const URL_RE = /\b(?:https?|wss?):\/\/[^\s"'`<>()\[\]{}\\,;|^]+/gi;
const PROTO_RELATIVE_RE = /(?:^|["'`(=\s])\/\/((?:[a-z0-9-]+\.)+[a-z]{2,})(?=[\/"'`:?#)\s]|$)/gi;
const QUOTED_HOST_RE = /["'`]((?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+([a-z]{2,}))["'`]/gi;
// Bare names in quotes count only with these endings, so file names such as "main.py" or "index.ts" aren't taken
// for hosts.
const BARE_TLDS = new Set(["com", "net", "org", "io", "co", "ai", "app", "dev", "cloud", "info", "biz", "me", "tv", "us",
  "uk", "de", "fr", "jp", "cn", "ru", "br", "ca", "au", "eu", "nl", "es", "it", "se", "ch", "kr", "xyz", "site",
  "online", "tech", "ly", "gg", "cc", "ws", "fm", "link", "page"]);

/** Should hosts be read from this file? Not from docs or lockfiles. */
export function scansHosts(file) {
  if (isLockfile(file)) return false;
  const ext = path.posix.extname(file).toLowerCase();
  if (DOC_EXT.has(ext) && !/^requirements.*\.txt$/.test(path.posix.basename(file))) return false;
  return true;
}

/** Hostnames in some lines (URLs, protocol-relative links, quoted bare hostnames). lines: [{ line, text }]. */
export function hostHits(file, lines) {
  if (!scansHosts(file)) return [];
  const out = [];
  for (const { line, text } of lines) {
    if (text.length > 20000) continue; // a minified bundle line: not something a person added by hand
    const seen = new Set();
    const add = (raw, url) => {
      const host = normalizeHost(raw);
      if (!host || !host.includes(".") || seen.has(host)) return;
      seen.add(host);
      out.push({ host, url: url || null, file, line });
    };
    for (const m of text.matchAll(URL_RE)) add(m[0], m[0]);
    for (const m of text.matchAll(PROTO_RELATIVE_RE)) add(m[1], "https://" + m[1]);
    for (const m of text.matchAll(QUOTED_HOST_RE)) if (BARE_TLDS.has(m[2].toLowerCase())) add(m[1]);
  }
  return out;
}

// ---------------------------------------------------------------------------------------------------------------
// Friendly product names for a few well-known hosts (kept small: only where the host names one product).

const PRODUCTS = [
  ["connect.facebook.net", "Meta Pixel"],
  ["static.hotjar.com", "Hotjar"],
  ["script.hotjar.com", "Hotjar"],
  ["googletagmanager.com", "Google Tag Manager"],
  ["google-analytics.com", "Google Analytics"],
  ["analytics.tiktok.com", "TikTok Pixel"],
];
export function productName(host) {
  for (const [h, name] of PRODUCTS) if (host === h || host.endsWith("." + h)) return name;
  return null;
}

// ---------------------------------------------------------------------------------------------------------------
// Findings

/**
 * Turns SDK hits and host hits into findings grouped by company: one finding per data collector.
 * Returns { findings, possible, stamp }. `linkHits` (optional) are hosts the hourly scam feed lists.
 */
export async function buildFindings({ sdk = [], hosts = [], links = [] }, data) {
  const { db, meta } = data;
  const groups = new Map();
  const roleOf = (r) => meta.roles[r] ?? meta.roles.other;
  const group = (key, company, kind) => {
    let g = groups.get(key);
    if (!g) {
      const role = roleOf(company.role);
      g = { key, kind, company: { id: company.id ?? null, name: company.name, parent: company.parent ?? null, role: company.role,
              role_label: company.role_label ?? role.label, risk: company.risk ?? role.risk },
            products: [], sdks: [], hosts: [], where: [], typically_collects: role.collects || [] };
      groups.set(key, g);
    }
    if (kind === "scam") g.kind = "scam";
    return g;
  };
  const addWhere = (g, w) => { if (!g.where.some((x) => x.file === w.file && x.line === w.line)) g.where.push(w); };
  const addProduct = (g, p) => { if (p && !g.products.includes(p)) g.products.push(p); };

  const possible = [];
  for (const h of sdk) {
    if (h.maybe) { possible.push(h); continue; }
    const c = meta.companies.get(h.sdk.company);
    const company = c ? { ...c } : { id: h.sdk.company, name: h.sdk.name, role: "other" };
    const g = group(company.id, company, "data_collector");
    addProduct(g, h.sdk.name);
    if (!g.sdks.includes(h.sdk.id)) g.sdks.push(h.sdk.id);
    addWhere(g, { file: h.file, line: h.line, what: h.package });
  }
  // Drop "possible" hits whose SDK was found for certain too.
  const certain = new Set(sdk.filter((h) => !h.maybe).map((h) => h.sdk.id));
  const possibleOut = [];
  for (const h of possible) if (!certain.has(h.sdk.id) && !possibleOut.some((p) => p.sdk.id === h.sdk.id)) possibleOut.push(h);

  const cache = new Map();
  for (const h of hosts) {
    let r = cache.get(h.host);
    if (!r) { r = await db.lookup(h.host); cache.set(h.host, r); }
    if (r.error || !(r.data_collector || r.kind === "scam")) continue;
    const key = r.company?.id || r.company?.name || registrable(h.host, meta.sharedEndings);
    const g = group(key, r.company || { name: key, role: "other" }, r.kind === "scam" ? "scam" : "data_collector");
    addProduct(g, productName(h.host));
    if (!g.hosts.includes(h.host)) g.hosts.push(h.host);
    addWhere(g, { file: h.file, line: h.line, what: h.host });
  }
  for (const h of links) {
    const key = "scam:" + h.match.name;
    const g = group(key, { name: h.match.name, role: "scam" }, "scam");
    if (!g.hosts.includes(h.host)) g.hosts.push(h.host);
    addWhere(g, { file: h.file, line: h.line, what: h.host });
  }

  const order = { high: 0, medium: 1, low: 2 };
  // Scam addresses first, then by risk; within a risk level, in the order they appear (the sort is stable).
  const findings = [...groups.values()].sort((a, b) =>
    (a.kind === "scam" ? -1 : 0) - (b.kind === "scam" ? -1 : 0) ||
    (order[a.company.risk] ?? 3) - (order[b.company.risk] ?? 3));
  return { findings, possible: possibleOut, stamp: data.stamp };
}

/** The names a headline uses for a finding: product names if known, otherwise the company. */
export function displayNames(f) { return f.products.length ? f.products : [f.company.name]; }

/** "A", "A and B", "A, B and C", "A, B, C and 2 more". */
export function joinNames(names, max = 4) {
  const n = [...new Set(names)];
  if (n.length > max) return n.slice(0, max).join(", ") + ` and ${n.length - max} more`;
  if (n.length <= 1) return n[0] || "";
  return n.slice(0, -1).join(", ") + " and " + n[n.length - 1];
}

/** Hints for Apple's App Privacy label and Google Play's Data safety form, from sdks.json hints_by_role. */
export function storeHints(findings, sdks) {
  const apple = { types: new Set(), purposes: new Set(), tracking: false };
  const google = { types: new Set(), purposes: new Set(), shared: false };
  let any = false;
  for (const f of findings) {
    const h = sdks.hints_by_role?.[f.company.role];
    if (!h || f.kind === "scam") continue;
    any = true;
    for (const t of h.apple?.types || []) apple.types.add(t);
    for (const p of h.apple?.purposes || []) apple.purposes.add(p);
    if (h.apple?.tracking) apple.tracking = true;
    for (const t of h.google?.types || []) google.types.add(t);
    for (const p of h.google?.purposes || []) google.purposes.add(p);
    if (h.google?.shared) google.shared = true;
  }
  if (!any) return null;
  return { apple: { types: [...apple.types], purposes: [...apple.purposes], tracking: apple.tracking },
           google: { types: [...google.types], purposes: [...google.purposes], shared: google.shared } };
}

// ---------------------------------------------------------------------------------------------------------------
// Whole-project scan

const SKIP_DIRS = new Set(["node_modules", ".git", "Pods", "build", "dist", ".next", ".nuxt", ".svelte-kit", "out",
  "vendor", ".gradle", "DerivedData", ".expo", "coverage", ".venv", "venv", "__pycache__", "Carthage", ".dart_tool",
  ".build", "target", ".idea", ".turbo", ".cache"]);
const TEXT_EXT = new Set([".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".vue", ".svelte", ".astro", ".html", ".htm",
  ".php", ".rb", ".py", ".go", ".java", ".kt", ".kts", ".swift", ".m", ".mm", ".h", ".c", ".cc", ".cpp", ".cs", ".dart",
  ".json", ".yaml", ".yml", ".toml", ".xml", ".plist", ".gradle", ".properties", ".erb", ".ejs", ".hbs", ".liquid",
  ".twig", ".jsp", ".rs", ".ex", ".exs", ".lua", ".scala", ".css", ".scss"]);
const MAX_FILE = 2 * 1024 * 1024;

/** Files worth reading in a project, as paths relative to dir (forward slashes). */
export function projectFiles(dir, { ignore = [] } = {}) {
  const out = [];
  const walk = (rel) => {
    let entries;
    try { entries = fs.readdirSync(path.join(dir, rel), { withFileTypes: true }); } catch { return; }
    for (const e of entries) {
      const r = rel ? `${rel}/${e.name}` : e.name;
      if (ignore.some((re) => re.test(r))) continue;
      if (e.isDirectory()) { if (!SKIP_DIRS.has(e.name)) walk(r); continue; }
      if (!e.isFile()) continue;
      if (dependencyKind(r) || TEXT_EXT.has(path.posix.extname(e.name).toLowerCase())) out.push(r);
    }
  };
  walk("");
  // Manifests before lockfiles, so a finding points at the line someone wrote.
  return out.sort((a, b) => Number(isLockfile(a)) - Number(isLockfile(b)) || a.localeCompare(b));
}

/** Scans a whole project folder. Returns { findings, possible, stamp, files }. */
export async function scanProject(dir, data, { ignore = [] } = {}) {
  const files = projectFiles(dir, { ignore });
  const sdk = [], hosts = [];
  for (const rel of files) {
    const full = path.join(dir, rel);
    let st; try { st = fs.statSync(full); } catch { continue; }
    if (st.size > MAX_FILE) continue;
    const text = fs.readFileSync(full, "utf8");
    if (text.includes("\u0000")) continue;
    const lines = text.split(/\r?\n/).map((t, i) => ({ line: i + 1, text: t }));
    sdk.push(...sdkHits(rel, lines, data.sdkIndex));
    hosts.push(...hostHits(rel, lines));
  }
  return { ...(await buildFindings({ sdk, hosts }, data)), files: files.length };
}

/** Turns glob patterns ("docs/**", "*.min.js") into regular expressions over forward-slash paths. */
export function globsToRegExps(patterns) {
  return patterns.map((p) => p.trim()).filter(Boolean).map((p) => {
    let re = "";
    for (let i = 0; i < p.length; i++) {
      const ch = p[i];
      if (ch === "*" && p[i + 1] === "*") { re += ".*"; i++; if (p[i + 1] === "/") i++; }
      else if (ch === "*") re += "[^/]*";
      else if (ch === "?") re += "[^/]";
      else re += ch.replace(/[.+^${}()|[\]\\]/g, "\\$&");
    }
    // A pattern without a slash matches at any depth ("*.min.js"); a folder pattern also matches what is inside it.
    return new RegExp((p.includes("/") ? "^" : "(^|/)") + re + "(/.*)?$");
  });
}

// ---------------------------------------------------------------------------------------------------------------
// Diffs

/** The lines a unified diff adds: [{ line, text }] with line numbers in the new file. */
export function addedLines(patch) {
  const out = [];
  let n = 0;
  for (const l of String(patch || "").split("\n")) {
    const h = l.match(/^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@/);
    if (h) { n = Number(h[1]); continue; }
    if (l.startsWith("+++") || l.startsWith("---") || l.startsWith("\\")) continue;
    if (l.startsWith("+")) { out.push({ line: n, text: l.slice(1) }); n++; }
    else if (l.startsWith(" ")) n++;
  }
  return out;
}

/** Splits a multi-file `git diff` into { file → patch }. */
export function splitGitDiff(diff) {
  const files = {};
  let cur = null;
  for (const l of diff.split("\n")) {
    const m = l.match(/^diff --git a\/(.+?) b\/(.+)$/);
    if (m) { cur = m[2]; files[cur] = ""; continue; }
    if (cur !== null) files[cur] += l + "\n";
  }
  return files;
}
