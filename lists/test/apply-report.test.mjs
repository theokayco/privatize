import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { applyReport, parseIssueForm, cleanDomain, ReportError } from "../tools/apply-report.mjs";

const read = (p) => JSON.parse(readFileSync(new URL(p, import.meta.url), "utf8"));
const data = () => ({ companies: read("../src/companies.json").companies, roles: read("../src/roles.json").roles, meta: read("../src/meta.json") });
const fixture = (n) => readFileSync(new URL(`fixtures/${n}`, import.meta.url), "utf8");

test("reads a GitHub issue form", () => {
  const f = parseIssueForm(fixture("wrong-company-issue.md"));
  assert.equal(f["what's right"], "AppLovin (applovin)");
  assert.equal(f["anything else"], "");
});

test("cleans what people type", () => {
  assert.equal(cleanDomain("https://Ads.Example.com:443/x?y"), "ads.example.com");
  assert.equal(cleanDomain("*.example.com."), "example.com");
  assert.equal(cleanDomain("not a domain"), null);
});

test("moves a domain to the right company", () => {
  const { companies, summary } = applyReport(fixture("wrong-company-issue.md"), data(), { issue: 7 });
  const adjust = companies.find((c) => c.id === "adjust"), applovin = companies.find((c) => c.id === "applovin");
  assert.deepEqual(adjust.domains, ["adjust.com"]);
  assert.ok(applovin.domains.includes("adjust.io"));
  assert.deepEqual(applovin.evidence, ["https://www.applovin.com/about", "https://example.org/filing.pdf"]);
  assert.match(summary, /Moves `adjust.io` from \*\*Adjust\*\*/);
});

test("adds a new company, sorted by id", () => {
  const { companies } = applyReport(fixture("new-company-issue.md"), data());
  const c = companies.find((x) => x.id === "example-metrics-and-co");
  assert.equal(c.role, "analytics");
  assert.equal(c.parent, "Example Holdings");
  assert.equal(c.data_collector, true);
  assert.deepEqual(c.domains, ["example-metrics.io", "metrics.example-metrics.com"]);
  const ids = companies.map((x) => x.id);
  assert.deepEqual(ids, [...ids].sort((a, b) => a.localeCompare(b)));
});

test("refuses without evidence, guesses, shared endings and taken domains", () => {
  const noEvidence = fixture("wrong-company-issue.md").replace(/### Evidence links[\s\S]*?### Anything/, "### Evidence links\n\n_No response_\n\n### Anything");
  assert.throws(() => applyReport(noEvidence, data()), ReportError);
  const unknown = fixture("wrong-company-issue.md").replace("AppLovin (applovin)", "Applov");
  assert.throws(() => applyReport(unknown, data()), /isn't in the map/);
  const sharedEnding = fixture("wrong-company-issue.md").replace("https://adjust.io/some/path", "github.io");
  assert.throws(() => applyReport(sharedEnding, data()), /share/);
  const taken = fixture("new-company-issue.md").replace("example-metrics.io", "graph.facebook.com");
  assert.throws(() => applyReport(taken, data()), /already belongs to Meta/);
});
