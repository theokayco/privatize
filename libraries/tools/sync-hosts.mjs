// Rewrites each library's host constants from platform.json (the one place for host names).
//   node libraries/tools/sync-hosts.mjs          rewrite
//   node libraries/tools/sync-hosts.mjs --check  exit 1 if any library is out of date
// A line marked "sync-hosts:api" gets hosts.api; "sync-hosts:docs" gets hosts.developer + paths.docs.
// Only the first http(s) URL on a marked line changes. No other file in libraries/ may name these hosts.
import { readFileSync, writeFileSync } from "node:fs";

const root = new URL("../", import.meta.url);
const platform = JSON.parse(readFileSync(new URL("../platform.json", root), "utf8"));
const want = { api: platform.hosts.api, docs: platform.hosts.developer + platform.paths.docs };
const FILES = ["js/src/hosts.js", "python/src/privatize/_hosts.py", "go/hosts.go", "swift/Sources/Privatize/Hosts.swift",
               "kotlin/src/main/kotlin/app/privatize/Hosts.kt"];
const check = process.argv.includes("--check");
let stale = 0;
for (const f of FILES) {
  const url = new URL(f, root);
  const before = readFileSync(url, "utf8");
  const seen = new Set();
  const after = before.split("\n").map((line) => {
    const m = /sync-hosts:(api|docs)\b/.exec(line);
    if (!m) return line;
    seen.add(m[1]);
    return line.replace(/https?:\/\/[^"'\s)]+/, want[m[1]]);
  }).join("\n");
  for (const k of Object.keys(want)) if (!seen.has(k)) throw new Error(`${f}: no line marked sync-hosts:${k}`);
  if (after !== before) {
    stale++;
    if (!check) writeFileSync(url, after);
    console.log(`${check ? "out of date" : "updated"}: ${f}`);
  }
}
console.log(stale ? `${stale} file(s) ${check ? "out of date" : "updated"}` : "all libraries match platform.json");
if (check && stale) process.exit(1);
