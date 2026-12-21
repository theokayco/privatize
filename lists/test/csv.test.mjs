import { test } from "node:test";
import assert from "node:assert/strict";
import { csvRow } from "../lib/csv.mjs";

// RFC 4180 reader, enough to check what csvRow writes.
function parseRow(line) {
  const fields = [];
  let field = "", quoted = false;
  for (let i = 0; i < line.length; i++) {
    const ch = line[i];
    if (quoted) {
      if (ch === '"' && line[i + 1] === '"') { field += '"'; i++; }
      else if (ch === '"') quoted = false;
      else field += ch;
    } else if (ch === '"') quoted = true;
    else if (ch === ",") { fields.push(field); field = ""; }
    else field += ch;
  }
  assert.equal(quoted, false, `unterminated quote in ${line}`);
  fields.push(field);
  return fields;
}

test("company names with commas and quotes read back unchanged", () => {
  for (const name of ["Example, Inc.", 'Example "Ads" Ltd', 'Say "hi", world', "Plain"]) {
    const values = ["example", name, "", "Ad tracking", "medium", "true", "example.com example.io"];
    assert.deepEqual(parseRow(csvRow(values)), values);
  }
});

test("only fields that need it are quoted", () => {
  assert.equal(csvRow(["a", "Example, Inc.", 'x"y', true]), 'a,"Example, Inc.","x""y",true');
});
