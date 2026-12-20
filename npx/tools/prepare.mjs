// Copies the lookup code and the offline data from the lists folder into this package, so it stands alone.
// Run with `npm run sync-lists` (not run on publish: a release ships the committed, signed files). If the lists folder isn't next to this package (a standalone checkout), the files
// already here are kept. Set PRIVATIZE_LISTS to point at another lists folder.
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const PKG = path.join(HERE, "..");
const LISTS = process.env.PRIVATIZE_LISTS || path.join(PKG, "..", "lists");
const copies = [
  ["lib/lookup.mjs", "lib/lookup.mjs"],
  ["dist/snapshot/privatize-snapshot.json.gz", "data/privatize-snapshot.json.gz"],
  ["dist/sdks.json", "data/sdks.json"],
];
if (!fs.existsSync(path.join(LISTS, "lib/lookup.mjs"))) {
  const missing = copies.filter(([, to]) => !fs.existsSync(path.join(PKG, to)));
  if (missing.length) { console.error(`prepare: no lists folder at ${LISTS}, and ${missing.map((m) => m[1]).join(", ")} missing`); process.exit(1); }
  console.error("prepare: no lists folder next to this package; keeping the bundled files");
  process.exit(0);
}
for (const [from, to] of copies) {
  fs.mkdirSync(path.dirname(path.join(PKG, to)), { recursive: true });
  fs.copyFileSync(path.join(LISTS, from), path.join(PKG, to));
}
const snap = JSON.parse(fs.readFileSync(path.join(PKG, "data/sdks.json"), "utf8"));
console.error(`prepare: copied lookup.mjs, snapshot and sdks.json (list_version ${snap.list_version})`);
