// Rewrites lib/hosts.mjs from the platform's platform.json (the one place for hosts, the GitHub home and prices),
// then replaces the old values with the new ones in this package's docs and files, so nothing else drifts.
// Usage: node tools/sync-config.mjs [path/to/platform.json]   (default: ../platform.json)
// The same script is in mcp/, npx/ and scan-action/.
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const PKG = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const SRC = path.resolve(process.argv[2] || path.join(PKG, "..", "platform.json"));
const OUT = path.join(PKG, "lib/hosts.mjs");

if (!fs.existsSync(SRC)) { console.error(`sync-config: no platform.json at ${SRC}; keeping lib/hosts.mjs`); process.exit(0); }
const p = JSON.parse(fs.readFileSync(SRC, "utf8"));
const dev = p.hosts.developer;
const next = {
  HOSTS: { api: p.hosts.api, mcp: p.hosts.mcp, developer: dev, docs: dev + p.paths.docs, dashboard: dev + p.paths.dashboard,
           pricing: dev + p.paths.pricing, app_site: p.hosts.app_site, status: p.hosts.status },
  GITHUB: { org: p.github.org, repo: p.github.repo, repo_url: `https://github.com/${p.github.repo}`,
            action_repo: p.github.action_repo_proposed, homebrew_tap: p.github.homebrew_tap_proposed },
  MCP_REGISTRY_NAME: `io.github.${p.github.org}/privatize`,
  EMAIL: p.email,
  FREE_EACH_MONTH: p.prices.free_each_month,
  PROGRAMS_FREE_EACH_MONTH: p.prices.programs_free_each_month,
};

let prev = null;
if (fs.existsSync(OUT)) { try { prev = await import(pathToFileURL(OUT).href + "?t=" + Date.now()); } catch { prev = null; } }

const body = Object.entries(next).map(([k, v]) => `export const ${k} = ${JSON.stringify(v, null, 2)};`).join("\n\n");
fs.writeFileSync(OUT, `// Generated from platform.json by tools/sync-config.mjs. Edit platform.json and run \`npm run sync-config\`;\n// don't edit this file, and don't write these hosts anywhere else in the code.\n\n${body}\n`);

// Replace old values with new ones in the package's own text files (README, server.json, action.yml, …).
const pairs = [];
const walkPairs = (a, b) => {
  if (typeof a === "string" && typeof b === "string") { if (a !== b) pairs.push([a, b]); return; }
  if (a && b && typeof a === "object") for (const k of Object.keys(b)) walkPairs(a[k], b[k]);
};
if (prev) for (const k of Object.keys(next)) walkPairs(prev[k], next[k]);
pairs.sort((x, y) => y[0].length - x[0].length);
if (pairs.length) {
  const skip = new Set(["node_modules", "data", ".git"]);
  const files = [];
  const walk = (d) => { for (const e of fs.readdirSync(d, { withFileTypes: true })) {
    const f = path.join(d, e.name);
    if (e.isDirectory()) { if (!skip.has(e.name)) walk(f); }
    else if (/\.(md|json|ya?ml|mjs|js|txt)$/.test(e.name) && f !== OUT) files.push(f);
  } };
  walk(PKG);
  for (const f of files) {
    let t = fs.readFileSync(f, "utf8"); const before = t;
    for (const [a, b] of pairs) t = t.split(a).join(b);
    if (t !== before) { fs.writeFileSync(f, t); console.error(`sync-config: updated ${path.relative(PKG, f)}`); }
  }
}
console.error(`sync-config: lib/hosts.mjs written (api ${next.HOSTS.api})`);
