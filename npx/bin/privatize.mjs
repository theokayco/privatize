#!/usr/bin/env node
// npx privatize: names the data collectors in a project, offline. MIT License. Copyright 2026 The Okay Company.
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { loadData, scanProject, storeHints, globsToRegExps, displayNames } from "../lib/audit.mjs";
import { GITHUB } from "../lib/hosts.mjs";

const BREW = `brew install ${GITHUB.homebrew_tap.replace("/homebrew-", "/")}/privatize`;

const HERE = path.dirname(fileURLToPath(import.meta.url));
const PKG = JSON.parse(fs.readFileSync(path.join(HERE, "../package.json"), "utf8"));
const DATA = path.join(HERE, "../data");

const tty = process.stdout.isTTY && !process.env.NO_COLOR;
const bold = (s) => (tty ? `\x1b[1m${s}\x1b[22m` : s);
const dim = (s) => (tty ? `\x1b[2m${s}\x1b[22m` : s);

const HELP = `privatize ${PKG.version}: name the companies your project talks to. Offline, no account.

Usage
  npx @privatize/cli audit [dir]        Find data collectors: tracking SDKs in dependency files and
                                   their addresses in source. Hints for Apple's App Privacy label
                                   and Google Play's Data safety form.
      --json                       Print JSON.
      --fail-on <what>             Exit 1 on: data-collectors, high-risk, or none (default).
      --ignore <glob>              Skip paths (repeatable), e.g. --ignore "docs/**".
  npx @privatize/cli who <host...>      Who is behind an address? (graph.facebook.com → Meta)
      --json                       Print JSON.
  npx @privatize/cli --version          Version and list version.

The full CLI (${BREW}) adds scan, report, check, sync and watch.
`;

function parse(argv) {
  const opts = { _: [], json: false, failOn: "none", ignore: [] };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    const val = () => { const v = a.includes("=") ? a.slice(a.indexOf("=") + 1) : argv[++i]; if (v === undefined) usage(`${a} needs a value`); return v; };
    if (a === "--json") opts.json = true;
    else if (a === "--fail-on" || a.startsWith("--fail-on=")) opts.failOn = val();
    else if (a === "--ignore" || a.startsWith("--ignore=")) opts.ignore.push(val());
    else if (a === "-h" || a === "--help") opts.help = true;
    else if (a === "-v" || a === "--version") opts.version = true;
    else if (a.startsWith("-")) usage(`Unknown option ${a}`);
    else opts._.push(a);
  }
  if (!["none", "data-collectors", "high-risk"].includes(opts.failOn)) usage(`--fail-on is none, data-collectors or high-risk`);
  return opts;
}
function usage(msg) { process.stderr.write(`${msg}\n\n${HELP}`); process.exit(2); }

async function main() {
  const opts = parse(process.argv.slice(2));
  const [cmd, ...rest] = opts._;
  if (opts.version && !cmd) {
    const sdks = JSON.parse(fs.readFileSync(path.join(DATA, "sdks.json"), "utf8"));
    console.log(`privatize ${PKG.version} (lists ${sdks.list_version}, updated ${sdks.updated_at})`);
    return;
  }
  if (opts.help || !cmd) { process.stdout.write(HELP); return; }
  if (cmd === "audit") return audit(rest[0] || ".", opts);
  if (cmd === "who") return who(rest, opts);
  usage(`Unknown command ${cmd}`);
}

async function who(hosts, opts) {
  if (!hosts.length) usage("Name at least one host, e.g. npx @privatize/cli who graph.facebook.com");
  const data = loadData(DATA);
  const out = [];
  for (const h of hosts) out.push(await data.db.lookup(h));
  if (opts.json) { console.log(JSON.stringify({ data: out, ...data.stamp }, null, 2)); return; }
  const w = Math.min(40, Math.max(...out.map((r, i) => (r.host || hosts[i]).length)));
  out.forEach((r, i) => {
    const name = (r.host || hosts[i]).padEnd(w);
    if (r.error) return console.log(`${name}  ${dim("Not a domain or hostname")}`);
    if (r.kind === "unlisted") return console.log(`${name}  ${dim("Not on Privatize's lists")}`);
    if (r.kind === "protected") return console.log(`${name}  ${dim("A service Privatize never blocks")}`);
    const c = r.company;
    const what = r.kind === "data_collector" ? "data collector" : r.kind === "scam" ? "on a scam list" : r.kind;
    const parent = c?.parent ? ` (${c.parent})` : "";
    console.log(`${name}  ${bold(c ? c.name + parent : "Unknown company")} · ${c?.role_label || ""} · ${what}`);
  });
  console.log(dim(`\nChecked offline · lists ${data.stamp.list_version}`));
}

async function audit(dir, opts) {
  const root = path.resolve(dir);
  if (!fs.existsSync(root) || !fs.statSync(root).isDirectory()) usage(`No folder at ${dir}`);
  const data = loadData(DATA);
  const res = await scanProject(root, data, { ignore: globsToRegExps(opts.ignore) });
  const hints = storeHints(res.findings, data.sdks);
  const count = res.findings.length;
  if (opts.json) {
    console.log(JSON.stringify({ object: "audit", path: root, files: res.files, count,
      data_collectors: res.findings.map(publicFinding), possible: res.possible.map(publicPossible), store_hints: hints,
      note: "Hints from kinds of service, not legal advice. Check what each SDK collects in your setup.", ...data.stamp }, null, 2));
  } else {
    report(dir, res, hints, data);
  }
  if (opts.failOn === "data-collectors" && count > 0) process.exitCode = 1;
  if (opts.failOn === "high-risk" && res.findings.some((f) => f.company.risk === "high" || f.kind === "scam")) process.exitCode = 1;
}

export function publicFinding(f) {
  return { company: f.company, kind: f.kind, products: f.products, sdks: f.sdks, hosts: f.hosts,
           where: f.where, typically_collects: f.typically_collects };
}
const publicPossible = (p) => ({ sdk: p.sdk.id, name: p.sdk.name, package: p.package, file: p.file, line: p.line });

function report(dir, res, hints, data) {
  const L = (s = "") => console.log(s);
  L(bold(`Privatize audit · ${dir}`));
  L(dim(`Read ${res.files} file${res.files === 1 ? "" : "s"}. Checked offline, lists ${data.stamp.list_version}.`));
  L();
  if (!res.findings.length) {
    L("No data collectors found.");
    L(dim("No tracking SDKs Privatize knows of in dependency files, and no addresses of data collectors in source."));
  } else {
    const n = res.findings.length;
    L(bold(`${n} data collector${n === 1 ? "" : "s"}`));
    for (const f of res.findings) {
      L();
      const parent = f.company.parent ? ` (${f.company.parent})` : "";
      const kind = f.kind === "scam" ? "On a scam list" : f.company.role_label;
      L(`  ${bold(f.company.name + parent)} · ${kind}${f.company.risk ? ` · ${f.company.risk} risk` : ""}`);
      const names = displayNames(f).filter((x) => x !== f.company.name);
      if (names.length) L(`    ${names.join(", ")}`);
      const where = f.where.slice(0, 4).map((w) => `${w.file}:${w.line}`).join(", ") + (f.where.length > 4 ? ` and ${f.where.length - 4} more` : "");
      L(`    ${dim("Where:")} ${where}`);
      if (f.typically_collects.length) L(`    ${dim("Services like it typically collect:")} ${f.typically_collects.join("; ")}`);
    }
  }
  if (res.possible.length) {
    L();
    L(bold("Possibly"));
    for (const p of res.possible) L(`  ${p.package} (${p.file}:${p.line}) can include ${p.sdk.name} when that part is turned on.`);
  }
  if (hints) {
    L();
    L(bold("Apple App Privacy label (hints)"));
    L(`  Data types: ${hints.apple.types.join(", ")}`);
    L(`  Purposes: ${hints.apple.purposes.join(", ")}`);
    L(`  Used to track people: ${hints.apple.tracking ? "likely yes, so the app may need to ask with App Tracking Transparency" : "likely no"}`);
    L();
    L(bold("Google Play Data safety (hints)"));
    L(`  Data types: ${hints.google.types.join(", ")}`);
    L(`  Purposes: ${hints.google.purposes.join(", ")}`);
    L(`  Shared with other companies: ${hints.google.shared ? "likely yes" : "likely no"}`);
    L();
    L(dim("Hints from kinds of service, not legal advice. Check what each SDK collects in your setup."));
  }
}

main().catch((e) => { console.error(`privatize: ${e.message}`); process.exit(2); });
