#!/usr/bin/env node
// Builds the Privatize open data: the company map, the SDK map, the lists, a signed offline snapshot, and the
// API's sharded index. No dependencies (Node 20+).
//
//   node tools/build.mjs                    # download the published weekly lists, check their hashes, build dist/
//   node tools/build.mjs --from DIR         # use lists already in DIR (blocklist*.txt and version.json)
//   PRIVATIZE_SIGNING_KEY=key.pem node tools/build.mjs   # also sign the snapshot (Ed25519, PKCS#8 PEM)
//
// Every output file carries list_version, updated_at and sources.
import { createHash, createPrivateKey, createPublicKey, sign } from "node:crypto";
import { mkdirSync, readFileSync, writeFileSync, existsSync, rmSync } from "node:fs";
import { gzipSync } from "node:zlib";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";
import { LIST, normalizeHost } from "../lib/lookup.mjs";
import { csvRow } from "../lib/csv.mjs";
import { missingCollectors, leftOutProblems } from "../lib/known.mjs";

const ROOT = join(dirname(fileURLToPath(import.meta.url)), "..");
const DIST = join(ROOT, "dist");
const CACHE = join(ROOT, ".cache");
const PUBLISHED = "https://privatizeapp.com/blocklist/";
const FILES = { "blocklist.txt": "collectorExact", "blocklist-wild.txt": "collectorDomain", "blocklist-security.txt": "scam",
                "blocklist-adult.txt": "adult", "blocklist-gambling.txt": "gambling" };
const arg = (name) => { const i = process.argv.indexOf(name); return i > 0 ? process.argv[i + 1] : null; };

export const SOURCES = [
  { name: "ShadowWhisperer/BlockLists", url: "https://github.com/ShadowWhisperer/BlockLists", license: "Unlicense",
    used_for: ["data_collectors", "scam", "adult", "gambling"] },
  { name: "AdAway default hosts", url: "https://github.com/AdAway/adaway.github.io", license: "CC BY 3.0",
    used_for: ["data_collectors"] },
  { name: "Privatize company map", url: "https://github.com/theokayco/privatize/tree/main/lists", license: "CC BY-SA 4.0",
    used_for: ["companies", "sdks", "data_collectors"] },
];

const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");
const readJSON = (p) => JSON.parse(readFileSync(p, "utf8"));

async function fetchChecked(url) {
  const res = await fetch(url, { redirect: "follow" });
  if (!res.ok || !res.url.startsWith("https://")) throw new Error(`${url}: HTTP ${res.status}`);
  return Buffer.from(await res.arrayBuffer());
}

async function loadLists() {
  const from = arg("--from");
  let version, bodies = {};
  if (from) {
    version = existsSync(join(from, "version.json")) ? readJSON(join(from, "version.json")) : { version: "local", sha256: {} };
    for (const f of Object.keys(FILES)) bodies[f] = readFileSync(join(from, f));
  } else {
    mkdirSync(CACHE, { recursive: true });
    version = JSON.parse((await fetchChecked(PUBLISHED + "version.json")).toString("utf8"));
    for (const f of Object.keys(FILES)) {
      const cached = join(CACHE, `${version.version}-${f}`);
      bodies[f] = existsSync(cached) ? readFileSync(cached) : await fetchChecked(PUBLISHED + f);
      writeFileSync(cached, bodies[f]);
    }
  }
  for (const [f, body] of Object.entries(bodies)) {
    const want = version.sha256?.[f];
    if (want && sha256(body) !== want) throw new Error(`${f}: hash does not match version.json`);
    if (!from && !want) throw new Error(`${f}: not in version.json`);
  }
  const lists = {};
  for (const [f, key] of Object.entries(FILES)) {
    lists[key] = bodies[f].toString("utf8").split("\n").map((l) => l.trim()).filter((l) => l && !l.startsWith("#"));
  }
  return { listVersion: version.version, lists };
}

function validate(companies, roles, sdks, meta) {
  const problems = [], ids = new Set(), domains = new Map();
  for (const c of companies) {
    if (!/^[a-z0-9]+(-[a-z0-9]+)*$/.test(c.id)) problems.push(`${c.id}: id must be lower-case words joined by -`);
    if (ids.has(c.id)) problems.push(`${c.id}: listed twice`);
    ids.add(c.id);
    if (!roles[c.role]) problems.push(`${c.id}: unknown role ${c.role}`);
    for (const d of c.domains) {
      if (normalizeHost(d) !== d) problems.push(`${c.id}: ${d} is not a plain lower-case domain`);
      if (domains.has(d)) problems.push(`${d}: belongs to both ${domains.get(d)} and ${c.id}`);
      domains.set(d, c.id);
    }
  }
  const sdkIds = new Set();
  for (const s of sdks.sdks) {
    if (sdkIds.has(s.id)) problems.push(`sdk ${s.id}: listed twice`);
    sdkIds.add(s.id);
    if (!ids.has(s.company)) problems.push(`sdk ${s.id}: unknown company ${s.company}`);
  }
  problems.push(...leftOutProblems(companies, meta.named_not_blocked ?? {}));
  if (problems.length) { console.error(problems.join("\n")); process.exit(2); }
}

async function main() {
  const { listVersion, lists } = await loadLists();
  const { companies } = readJSON(join(ROOT, "src/companies.json"));
  const { roles } = readJSON(join(ROOT, "src/roles.json"));
  const sdks = readJSON(join(ROOT, "src/sdks.json"));
  const meta = readJSON(join(ROOT, "src/meta.json"));
  validate(companies, roles, sdks, meta);

  // The data collectors our map names that the weekly lists miss, blocked with everything under them.
  const added = missingCollectors(lists, companies, meta.named_not_blocked);
  lists.collectorDomain = [...lists.collectorDomain, ...added].sort();

  // Which SDKs each company makes.
  for (const c of companies) c.sdks = sdks.sdks.filter((s) => s.company === c.id).map((s) => s.id);

  const updatedAt = new Date().toISOString().replace(/\.\d+Z$/, "Z");
  const mapVersion = sha256(JSON.stringify([companies, roles, sdks.sdks])).slice(0, 12);
  const stamp = { list_version: listVersion, map_version: mapVersion, updated_at: updatedAt, sources: SOURCES };

  // The index: every name → list bits and the company that owns it.
  const index = new Map();
  const entry = (name) => { let e = index.get(name); if (!e) { e = {}; index.set(name, e); } return e; };
  for (const [key, names] of Object.entries(lists)) for (const n of names) { const e = entry(n); e.l = (e.l || 0) | LIST[key]; }
  for (const c of companies) for (const d of c.domains) entry(d).c = c.id;

  rmSync(DIST, { recursive: true, force: true });
  mkdirSync(join(DIST, "lists"), { recursive: true });
  mkdirSync(join(DIST, "api", "shards"), { recursive: true });
  const out = (rel, body) => { const p = join(DIST, rel); mkdirSync(dirname(p), { recursive: true }); writeFileSync(p, body); return p; };

  const companiesDoc = { ...stamp, license: "CC BY-SA 4.0", roles, companies };
  out("companies.json", JSON.stringify(companiesDoc, null, 2) + "\n");
  out("sdks.json", JSON.stringify({ ...stamp, license: "CC BY-SA 4.0", hints_by_role: sdks.hints_by_role, sdks: sdks.sdks }, null, 2) + "\n");
  out("companies.csv", "id,name,parent,role,risk,data_collector,domains\n" + companies.map((c) =>
    csvRow([c.id, c.name, c.parent ?? "", roles[c.role].label, roles[c.role].risk ?? "", c.data_collector, c.domains.join(" ")])).join("\n") + "\n");

  const listNames = { collectorExact: "data-collectors-exact", collectorDomain: "data-collectors", scam: "scam",
                      adult: "adult", gambling: "gambling" };
  const listMeaning = { collectorExact: "Exact hosts only.", collectorDomain: "Each domain and everything under it.",
                        scam: "Each domain and everything under it.", adult: "Each domain and everything under it.",
                        gambling: "Each domain and everything under it." };
  for (const [key, names] of Object.entries(lists)) {
    const head = [`# Privatize ${listNames[key]} list. ${listMeaning[key]}`, `# list_version: ${listVersion}`,
                  `# updated_at: ${updatedAt}`, ...SOURCES.filter((s) => s.used_for.includes(key.startsWith("collector") ? "data_collectors" : key))
                    .map((s) => `# source: ${s.name} (${s.used_for.includes("companies") ? "our own names, CC BY 3.0 here" : s.license}) ${s.url}`),
                  `# license: ${key.startsWith("collector") ? "CC BY 3.0 (includes AdAway's hosts)" : "Unlicense (public domain)"}`];
    out(`lists/${listNames[key]}.txt`, head.join("\n") + "\n" + names.join("\n") + "\n");
  }

  // The offline snapshot: everything a local lookup needs, in one file.
  const snapshot = { format: 1, ...stamp, license: "Data: CC BY-SA 4.0 (company map) and CC BY 3.0 (lists). See LICENSE-DATA.md.",
    shared_endings: meta.shared_endings, protected: meta.protected, roles,
    companies: companies.map(({ id, name, parent, role, data_collector, domains }) => ({ id, name, parent, role, data_collector, domains })),
    lists: Object.fromEntries(Object.entries(lists).map(([k, v]) => [listNames[k], v])) };
  const snapJSON = Buffer.from(JSON.stringify(snapshot));
  const snapGz = gzipSync(snapJSON, { level: 9 });
  out("snapshot/privatize-snapshot.json.gz", snapGz);

  // The API's index, in 256 shards by the first two hex characters of each name's SHA-256.
  const shards = Array.from({ length: 256 }, () => ({}));
  for (const [name, e] of index) shards[parseInt(sha256(name).slice(0, 2), 16)][name] = e;
  shards.forEach((s, i) => out(`api/shards/${i.toString(16).padStart(2, "0")}.json`, JSON.stringify(s)));
  out("api/meta.json", JSON.stringify({ ...stamp, roles, shared_endings: meta.shared_endings, protected: meta.protected,
    companies: companies.map(({ id, name, parent, role, data_collector, domains, sdks: s }) => ({ id, name, parent, role, data_collector, domains, sdks: s })) }));

  // The manifest names every file with its hash; signed when a key is given.
  const files = {};
  for (const rel of ["companies.json", "sdks.json", "companies.csv", "snapshot/privatize-snapshot.json.gz",
                     ...Object.values(listNames).map((n) => `lists/${n}.txt`)]) {
    const body = readFileSync(join(DIST, rel));
    files[rel] = { sha256: sha256(body), bytes: body.length };
  }
  const manifest = { ...stamp, counts: { companies: companies.length, sdks: sdks.sdks.length,
    ...Object.fromEntries(Object.entries(lists).map(([k, v]) => [listNames[k], v.length])) }, files };
  const keyPath = process.env.PRIVATIZE_SIGNING_KEY;
  if (keyPath) {
    const key = createPrivateKey(readFileSync(keyPath));
    manifest.public_key = createPublicKey(key).export({ type: "spki", format: "der" }).toString("base64");
  }
  const manifestBody = Buffer.from(JSON.stringify(manifest, null, 2) + "\n");
  out("manifest.json", manifestBody);
  if (keyPath) out("manifest.sig", sign(null, manifestBody, createPrivateKey(readFileSync(keyPath))).toString("base64") + "\n");

  console.log(`list_version ${listVersion} · map ${mapVersion} · ${companies.length} companies · ${sdks.sdks.length} SDKs · ` +
    `${index.size.toLocaleString()} names (${added.length} data collectors added from our map) · snapshot ${(snapGz.length / 1e6).toFixed(1)} MB${keyPath ? " · signed" : ""}`);
}

main().catch((e) => { console.error(e.message); process.exit(1); });
