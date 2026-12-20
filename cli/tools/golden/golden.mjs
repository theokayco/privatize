// Writes testdata/lookup/golden.json: what lists/lib/lookup.mjs answers for each line of testdata/lookup/hosts.txt.
// The Go test compares the port with it. Run from cli/: node tools/golden/golden.mjs ../lists
import { readFileSync, writeFileSync } from "node:fs";
import { gunzipSync } from "node:zlib";
import { join, resolve } from "node:path";
import { pathToFileURL } from "node:url";
const lists = resolve(process.argv[2] || "../lists");
const { fromSnapshot } = await import(pathToFileURL(join(lists, "lib/lookup.mjs")));
const snap = JSON.parse(gunzipSync(readFileSync(join(lists, "dist/snapshot/privatize-snapshot.json.gz"))));
const { lookup } = fromSnapshot(snap);
const out = { list_version: snap.list_version, map_version: snap.map_version, results: [] };
for (const h of readFileSync("testdata/lookup/hosts.txt", "utf8").split("\n").filter(Boolean)) {
  const r = await lookup(h);
  out.results.push({ input: h, answer: r.error ? { error: r.error } : r });
}
writeFileSync("testdata/lookup/golden.json", JSON.stringify(out, null, 1) + "\n");
console.log(`wrote ${out.results.length} answers for list ${snap.list_version}`);
