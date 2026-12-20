#!/usr/bin/env node
// Turns an accepted "Wrong company" or "New company" issue into an edit of src/companies.json.
// Used by .github/workflows/report-to-pr.yml once a maintainer labels the issue "accepted". No dependencies (Node 20+).
//
//   node tools/apply-report.mjs --body issue.md [--summary out.md] [--issue 123]
//   ISSUE_BODY="..." node tools/apply-report.mjs
//
// Exit codes: 0 = companies.json changed, 3 = the report can't be applied (the reason is printed and written to
// --summary, so the workflow can post it on the issue), 1 = something else went wrong.
//
// It never guesses: a domain moves only to a company named in the report, every change needs at least one https
// evidence link, and anything unclear is refused for a person to look at.
import { readFileSync, writeFileSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = join(dirname(fileURLToPath(import.meta.url)), "..");

export class ReportError extends Error {}

/** GitHub issue forms render each answer under "### <label>". Returns { label (lower case): answer }. */
export function parseIssueForm(body) {
  const out = {};
  const parts = String(body || "").replace(/\r\n/g, "\n").split(/^###\s+/m).slice(1);
  for (const part of parts) {
    const nl = part.indexOf("\n");
    const label = (nl < 0 ? part : part.slice(0, nl)).trim().toLowerCase();
    let value = nl < 0 ? "" : part.slice(nl + 1).trim();
    if (value === "_No response_" || value === "None") value = "";
    out[label] = value;
  }
  return out;
}

/** Finds an answer by the start of its label, so small wording changes in the form don't break the script. */
function field(form, ...starts) {
  for (const s of starts) {
    const key = Object.keys(form).find((k) => k.startsWith(s));
    if (key !== undefined) return form[key];
  }
  return "";
}

/** A plain lower-case domain from whatever was typed: a URL, a host with a port, a trailing dot. */
export function cleanDomain(input) {
  let s = String(input || "").trim().toLowerCase().replace(/^`+|`+$/g, "");
  s = s.replace(/^[a-z][a-z0-9+.-]*:\/\//, "").split(/[/?#\s]/)[0].replace(/:\d+$/, "").replace(/\.$/, "");
  if (s.startsWith("*.")) s = s.slice(2);
  if (!/^(?=.{1,253}$)([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,62}[a-z0-9]$/.test(s)) return null;
  return s;
}

export function slug(name) {
  return String(name || "").toLowerCase().normalize("NFKD").replace(/[̀-ͯ]/g, "")
    .replace(/&/g, " and ").replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
}

function evidenceLinks(text) {
  const links = [...String(text || "").matchAll(/https:\/\/[^\s<>()"'`\]]+/g)].map((m) => m[0].replace(/[.,;]+$/, ""));
  return [...new Set(links)];
}

/** The role from a dropdown answer like "Ad network (ads)", or a bare id. */
function roleFrom(answer, roles) {
  const m = /\(([a-z]+)\)\s*$/.exec(answer.trim()) || /^([a-z]+)$/.exec(answer.trim());
  const id = m ? m[1] : Object.keys(roles).find((k) => roles[k].label.toLowerCase() === answer.trim().toLowerCase());
  return id && roles[id] ? id : null;
}

const LIST_CATEGORY = { ads: "advertising", exchange: "advertising", social: "advertising", broker: "advertising",
                        service: "service", apple: "apple-telemetry" };

/** Finds a company by id or by its exact name (case ignored). Never by a partial match. */
function findCompany(companies, answer) {
  const a = answer.trim();
  if (!a) return null;
  const id = /\(([a-z0-9-]+)\)\s*$/.exec(a)?.[1] || a.toLowerCase();
  return companies.find((c) => c.id === id) || companies.find((c) => c.name.toLowerCase() === a.toLowerCase()) || null;
}

/**
 * Applies one report to the data in memory. Returns { companies, summary } or throws ReportError.
 * kind: "wrong-company" or "new-company" (read from the form if not given).
 */
export function applyReport(body, { companies, roles, meta }, { issue } = {}) {
  const form = parseIssueForm(body);
  const kind = field(form, "report type") || (field(form, "company name") && field(form, "domains") ? "new-company" : "wrong-company");
  const evidence = evidenceLinks(field(form, "evidence"));
  if (!evidence.length) throw new ReportError("No evidence link. Add at least one https link that shows who runs the domain (the company's own docs, a registry entry, a filing).");
  const shared = new Set(meta.shared_endings || []), protectedHosts = new Set(meta.protected || []);
  const checkDomain = (d) => {
    if (shared.has(d)) throw new ReportError(`${d} is an ending many owners share, so it can't belong to one company. Report the full name under it instead.`);
    if (protectedHosts.has(d)) throw new ReportError(`${d} is on the protected list (devices rely on it), so it isn't mapped here. A maintainer can look at it by hand.`);
  };
  const list = companies.map((c) => ({ ...c, domains: [...c.domains] }));
  const owner = (d) => list.find((c) => c.domains.includes(d));
  const lines = [];
  const ref = issue ? ` (#${issue})` : "";

  if (kind.startsWith("new")) {
    const name = field(form, "company name").trim();
    if (!name) throw new ReportError("The company's name is missing.");
    const id = slug(field(form, "company id") || name);
    if (!/^[a-z0-9]+(-[a-z0-9]+)*$/.test(id)) throw new ReportError(`Couldn't make an id from "${name}". Add one in the form (lower-case words joined by -).`);
    if (list.some((c) => c.id === id)) throw new ReportError(`There is already a company with the id ${id}. Use the "Wrong company" form to add a domain to it.`);
    const role = roleFrom(field(form, "kind of service", "role"), roles);
    if (!role || role === "scam") throw new ReportError("Pick the kind of service from the list. Scam sites go to the scam list, not the company map.");
    const domains = [...new Set(field(form, "domains").split(/[\n,]+/).map((d) => d.replace(/^[-*]\s*/, "")).filter((d) => d.trim()).map((d) => {
      const c = cleanDomain(d);
      if (!c) throw new ReportError(`"${d.trim()}" isn't a domain.`);
      return c;
    }))];
    if (!domains.length) throw new ReportError("List at least one domain.");
    for (const d of domains) {
      checkDomain(d);
      const o = owner(d);
      if (o) throw new ReportError(`${d} already belongs to ${o.name} (${o.id}). Use the "Wrong company" form to move it.`);
    }
    const parent = field(form, "parent company").trim() || null;
    const collectsAnswer = field(form, "data collector").toLowerCase();
    const dataCollector = role === "service" ? false : !collectsAnswer.startsWith("no");
    list.push({ id, name, parent, role, data_collector: dataCollector, list_category: LIST_CATEGORY[role] || "analytics",
                domains: domains.sort(), sdks: [], evidence });
    lines.push(`Adds **${name}** (\`${id}\`), ${roles[role].label.toLowerCase()}${parent ? `, part of ${parent}` : ""}, with ${domains.map((d) => `\`${d}\``).join(", ")}${ref}.`);
  } else {
    const domain = cleanDomain(field(form, "domain"));
    if (!domain) throw new ReportError("The domain is missing or isn't a domain.");
    checkDomain(domain);
    const target = findCompany(list, field(form, "what's right", "correct company", "right company"));
    if (!target) throw new ReportError("The correct company isn't in the map yet (or its name doesn't match exactly). Use the \"New company\" form to add it with this domain.");
    const from = owner(domain);
    if (from && from.id === target.id) throw new ReportError(`${domain} already belongs to ${target.name}. Nothing to change.`);
    if (from) from.domains = from.domains.filter((d) => d !== domain);
    target.domains = [...target.domains, domain].sort();
    target.evidence = [...new Set([...(target.evidence || []), ...evidence])];
    lines.push(from ? `Moves \`${domain}\` from **${from.name}** (\`${from.id}\`) to **${target.name}** (\`${target.id}\`)${ref}.`
                    : `Adds \`${domain}\` to **${target.name}** (\`${target.id}\`)${ref}.`);
    if (from && from.domains.length === 0) lines.push(`${from.name} has no domains left; a maintainer should decide whether to remove it.`);
  }
  list.sort((a, b) => a.id.localeCompare(b.id));
  lines.push("", "Evidence:", ...evidence.map((e) => `- ${e}`));
  return { companies: list, summary: lines.join("\n") };
}

async function main() {
  const arg = (n) => { const i = process.argv.indexOf(n); return i > 0 ? process.argv[i + 1] : null; };
  const body = arg("--body") ? readFileSync(arg("--body"), "utf8") : process.env.ISSUE_BODY;
  if (!body) { console.error("Give the issue body with --body FILE or ISSUE_BODY."); process.exit(1); }
  const srcPath = join(ROOT, "src/companies.json");
  const doc = JSON.parse(readFileSync(srcPath, "utf8"));
  const { roles } = JSON.parse(readFileSync(join(ROOT, "src/roles.json"), "utf8"));
  const meta = JSON.parse(readFileSync(join(ROOT, "src/meta.json"), "utf8"));
  const summaryPath = arg("--summary");
  try {
    const { companies, summary } = applyReport(body, { companies: doc.companies, roles, meta }, { issue: arg("--issue") || process.env.ISSUE_NUMBER });
    writeFileSync(srcPath, JSON.stringify({ ...doc, companies }, null, 2) + "\n");
    if (summaryPath) writeFileSync(summaryPath, summary + "\n");
    console.log(summary);
  } catch (e) {
    if (!(e instanceof ReportError)) throw e;
    if (summaryPath) writeFileSync(summaryPath, e.message + "\n");
    console.error(e.message);
    process.exit(3);
  }
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) main().catch((e) => { console.error(e.stack || e.message); process.exit(1); });
