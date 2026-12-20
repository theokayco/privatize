// The vendored lookup.mjs must stay the same code as the reference in lists/lib (comments aside).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, existsSync } from "node:fs";

const ref = new URL("../../../lists/lib/lookup.mjs", import.meta.url);
const code = (s) => s.split("\n").filter((l) => !l.trim().startsWith("//")).join("\n");
test("src/lookup.mjs matches lists/lib/lookup.mjs", { skip: !existsSync(ref) && "lists/ not here" }, () => {
  assert.equal(code(readFileSync(new URL("../src/lookup.mjs", import.meta.url), "utf8")), code(readFileSync(ref, "utf8")));
});
