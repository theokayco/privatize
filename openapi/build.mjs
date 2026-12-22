#!/usr/bin/env node
// The Privatize API described in OpenAPI 3.1. Writes openapi.json, openapi.yaml, a Bruno collection and llms.txt.
//   node openapi/build.mjs
import { writeFileSync, mkdirSync, rmSync } from "node:fs";
import { join } from "node:path";

const HERE = new URL(".", import.meta.url).pathname;
import { readFileSync } from "node:fs";
const CFG = JSON.parse(readFileSync(join(HERE, "../platform.json"), "utf8"));
const API = CFG.hosts.api, DEV = CFG.hosts.developer, DOCS = DEV + CFG.paths.docs, DASH = DEV + CFG.paths.dashboard, PRICING = DEV + CFG.paths.pricing, GH = "https://github.com/" + CFG.github.repo;
const DEMO = "pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01";
const ref = (n) => ({ $ref: `#/components/schemas/${n}` });
const problemRefs = (...codes) => Object.fromEntries(codes.map((c) => [c, { $ref: `#/components/responses/${{ 400: "BadRequest", 401: "Unauthorized", 402: "PaymentRequired", 403: "Forbidden", 404: "NotFound", 409: "Conflict", 429: "TooManyRequests" }[c]}` }]));
const okJson = (schema, description = "OK", extraHeaders = {}) => ({ description, headers: { ...rateHeaders, ...extraHeaders }, content: { "application/json": { schema } } });
const rateHeaders = {
  "Privatize-Request-Id": { $ref: "#/components/headers/RequestId" },
  "RateLimit-Limit": { $ref: "#/components/headers/RateLimitLimit" },
  "RateLimit-Remaining": { $ref: "#/components/headers/RateLimitRemaining" },
  "RateLimit-Reset": { $ref: "#/components/headers/RateLimitReset" },
};
const stamp = {
  list_version: { type: "string", description: "Version of the weekly lists that answered (a date).", examples: ["2026-12-14"] },
  updated_at: { type: "string", format: "date-time" },
  sources: { type: "array", items: ref("Source") },
};

const spec = {
  openapi: "3.1.0",
  info: {
    title: "Privatize API", version: "2026-12-20",
    summary: "Find and block data collectors.",
    description: "Look up which company is behind an address, check links for scams, and read company profiles.\n\n" +
      "**Free every month:** 100,000 lookups and 10,000 link checks, no card. Then $25 per million lookups and $100 per million link checks, from prepaid credit. Open-source projects, nonprofits and students: 1,000,000 lookups and 100,000 link checks free each month.\n\n" +
      "**Privacy:** we count requests and never store what you looked up. For link checks you can send only the first 5 characters of a hash (`/v1/check/range/{prefix}`), so we never see the link.\n\n" +
      "**Try it now** with the demo key `" + DEMO + "` (10 requests a minute).",
    contact: { name: "Privatize Developers", email: CFG.email.developers, url: DASH },
    termsOfService: CFG.hosts.app_site + "/terms/api/",
    license: { name: "API description: MIT", identifier: "MIT" },
    "x-logo": { url: DEV + "/assets/icon.png" },
  },
  servers: [{ url: API, description: "Production" }, { url: "http://localhost:8917", description: "Local development" }],
  security: [{ bearer: [] }],
  tags: [
    { name: "Lookups", description: "Which company is behind an address. Each answer counts as one lookup." },
    { name: "Link checks", description: "Is a link on a scam, phishing or malware list? Each check counts as one link check." },
    { name: "Companies", description: "The Privatize company map." },
    { name: "Data", description: "Free reference data: versions, the offline snapshot, the SDK map, badges." },
    { name: "Account", description: `For the dashboard at ${DASH} (signed-in sessions, not API keys).` },
    { name: "CLI Pro", description: "Upgrade and licence keys for the Privatize CLI. Pro in the phone app includes CLI Pro (approve `privatize login` on the phone)." },
    { name: "MCP", description: "Model Context Protocol server for AI agents." },
  ],
  paths: {
    "/v1/domain/{host}": { get: {
      tags: ["Lookups"], operationId: "lookupDomain", summary: "Look up one address",
      description: "Names the company behind a domain or hostname, the kind of service, and which lists name it. Accepts a URL too (only the host is used).",
      parameters: [{ name: "host", in: "path", required: true, schema: { type: "string" }, examples: { facebook: { value: "graph.facebook.com" }, appsflyer: { value: "app.appsflyer.com" } } }],
      responses: { 200: okJson(ref("Domain")), ...problemRefs(400, 401, 402, 403, 429) },
      "x-codeSamples": samples("GET", "/v1/domain/graph.facebook.com"),
    } },
    "/v1/domains": { post: {
      tags: ["Lookups"], operationId: "lookupDomains", summary: "Look up many addresses",
      description: "Up to 1,000 domains a request. Each different domain counts once; repeats in the same request are free. Send an `Idempotency-Key` to retry safely without being counted twice.",
      parameters: [{ $ref: "#/components/parameters/IdempotencyKey" }],
      requestBody: { required: true, content: { "application/json": { schema: { type: "object", required: ["domains"], properties: { domains: { type: "array", items: { type: "string" }, minItems: 1, maxItems: 1000 } } },
        example: { domains: ["graph.facebook.com", "app.appsflyer.com", "example.org"] } } } },
      responses: { 200: okJson({ type: "object", properties: { object: { const: "list" }, count: { type: "integer" }, counted: { type: "integer", description: "How many lookups this request was charged (0 on an idempotent replay)." }, data: { type: "array", items: ref("Domain") }, ...stamp } }), ...problemRefs(400, 401, 402, 403, 409, 429) },
      "x-codeSamples": samples("POST", "/v1/domains", { domains: ["graph.facebook.com", "app.appsflyer.com"] }),
    } },
    "/v1/check": { get: {
      tags: ["Link checks"], operationId: "checkLink", summary: "Check a link",
      description: "Checks the link's host and each parent domain against the scam feed (updated hourly). For privacy, prefer the range check.",
      parameters: [{ name: "url", in: "query", required: true, schema: { type: "string" }, example: "https://scam.test.privatize.app/login" }],
      responses: { 200: okJson(ref("LinkCheck")), ...problemRefs(400, 401, 402, 403, 429) },
      "x-codeSamples": samples("GET", "/v1/check?url=https%3A%2F%2Fexample.com%2Flogin"),
    } },
    "/v1/check/range/{prefix}": { get: {
      tags: ["Link checks"], operationId: "checkRange", summary: "Check a link privately (hash prefix)",
      description: "We can't see what you check. Hash the link's host and each parent domain with SHA-256, send the first 5 hex characters of one hash, and compare the suffixes you get back with your hashes locally. Send `Privatize-Padding: true` to get random padding entries too, so the answer's size gives nothing away.",
      parameters: [{ name: "prefix", in: "path", required: true, schema: { type: "string", pattern: "^[0-9a-fA-F]{5}$" }, example: "a94a8" },
                   { name: "Privatize-Padding", in: "header", schema: { type: "string", enum: ["true", "false"] } }],
      responses: { 200: okJson(ref("HashRange")), ...problemRefs(401, 402, 403, 429) },
    } },
    "/v1/company/{id}": { get: {
      tags: ["Companies"], operationId: "getCompany", summary: "A company's profile",
      parameters: [{ name: "id", in: "path", required: true, schema: { type: "string", pattern: "^[a-z0-9-]+$" }, example: "appsflyer" }],
      responses: { 200: okJson(ref("Company")), ...problemRefs(401, 402, 404, 429) },
      "x-codeSamples": samples("GET", "/v1/company/appsflyer"),
    } },
    "/v1/companies": { get: {
      tags: ["Companies"], operationId: "listCompanies", summary: "List or search companies",
      parameters: [{ name: "q", in: "query", schema: { type: "string" } }, { name: "role", in: "query", schema: ref("Role") },
                   { name: "limit", in: "query", schema: { type: "integer", minimum: 1, maximum: 100, default: 100 } },
                   { name: "starting_after", in: "query", schema: { type: "string" }, description: "A company id: the page after it." }],
      responses: { 200: okJson({ type: "object", properties: { object: { const: "list" }, data: { type: "array", items: ref("CompanySummary") }, has_more: { type: "boolean" }, ...stamp } }), ...problemRefs(401, 402, 429) },
    } },
    "/v1/lists/version": { get: { tags: ["Data"], operationId: "listsVersion", summary: "Current data versions", security: [], responses: { 200: okJson({ type: "object" }) } } },
    "/v1/snapshot": { get: { tags: ["Data"], operationId: "snapshot", summary: "Offline snapshot (free, weekly)", security: [],
      description: "Everything a local lookup needs, gzipped JSON. Check it against the signed manifest in " + GH + "/tree/main/lists.",
      responses: { 200: { description: "gzip", content: { "application/gzip": { schema: { type: "string", contentMediaType: "application/gzip" } } } } } } },
    "/v1/snapshot/links": { get: { tags: ["Data"], operationId: "linkSnapshot", summary: "Offline link-check set (paid, hourly)",
      description: "Hashed link-check set for offline checks. Included with CLI Pro and with accounts that have credit.",
      responses: { 200: { description: "gzip", content: { "application/gzip": { schema: { type: "string", contentMediaType: "application/gzip" } } } }, ...problemRefs(401, 402, 403) } } },
    "/v1/sdks": { get: { tags: ["Data"], operationId: "sdks", summary: "Tracking SDKs by package name", security: [], responses: { 200: okJson({ type: "object" }) } } },
    "/v1/badge/site/{site}.svg": { get: { tags: ["Data"], operationId: "siteBadge", summary: "Website badge", security: [],
      description: "\"0 data collectors\" badge for a website. Checks the home page's HTML once a day.",
      parameters: [{ name: "site", in: "path", required: true, schema: { type: "string" }, example: "privatize.app" }],
      responses: { 200: { description: "SVG", content: { "image/svg+xml": { schema: { type: "string" } } } } } } },
    "/v1/health": { get: { tags: ["Data"], operationId: "health", summary: "Health and versions", security: [], responses: { 200: okJson({ type: "object" }) } } },
    "/v1/auth/email": { post: { tags: ["Account"], operationId: "signInEmail", summary: "Email a sign-in link", security: [],
      requestBody: { required: true, content: { "application/json": { schema: { type: "object", required: ["email"], properties: { email: { type: "string", format: "email" } } } } } },
      responses: { 200: okJson({ type: "object" }), ...problemRefs(400, 429) } } },
    "/v1/auth/verify": { post: { tags: ["Account"], operationId: "signInVerify", summary: "Exchange the link's token for a session", security: [],
      requestBody: { required: true, content: { "application/json": { schema: { type: "object", required: ["token"], properties: { token: { type: "string" } } } } } },
      responses: { 200: okJson({ type: "object" }), ...problemRefs(400) } } },
    "/v1/account": {
      get: { tags: ["Account"], operationId: "getAccount", summary: "Balance, usage this month, caps and alerts", security: [{ session: [] }], responses: { 200: okJson(ref("Account")), ...problemRefs(401) } },
      patch: { tags: ["Account"], operationId: "updateAccount", summary: "Spend cap, alerts, auto top-up", security: [{ session: [] }],
        requestBody: { content: { "application/json": { schema: { type: "object", properties: { spend_cap_cents: { type: ["integer", "null"] }, alerts: { type: "boolean" },
          auto_topup: { type: "object", properties: { enabled: { type: "boolean" }, threshold_cents: { type: "integer", minimum: 100 }, amount_cents: { type: "integer", minimum: 1000 } } } } } } } },
        responses: { 200: okJson({ type: "object" }), ...problemRefs(400, 401) } } },
    "/v1/keys": {
      get: { tags: ["Account"], operationId: "listKeys", summary: "API keys", security: [{ session: [] }], responses: { 200: okJson({ type: "object" }), ...problemRefs(401) } },
      post: { tags: ["Account"], operationId: "createKey", summary: "Make a key", security: [{ session: [] }],
        requestBody: { content: { "application/json": { schema: { type: "object", properties: { name: { type: "string" }, mode: { enum: ["live", "test"] }, type: { enum: ["secret", "publishable"] }, allowed_origins: { type: "array", items: { type: "string" } } } } } } },
        responses: { 201: okJson({ type: "object" }), ...problemRefs(400, 401) } } },
    "/v1/keys/{id}": { delete: { tags: ["Account"], operationId: "revokeKey", summary: "Revoke a key", security: [{ session: [] }], parameters: [{ name: "id", in: "path", required: true, schema: { type: "string" } }], responses: { 200: okJson({ type: "object" }), ...problemRefs(401, 404) } } },
    "/v1/keys/{id}/roll": { post: { tags: ["Account"], operationId: "rollKey", summary: "Replace a key with a new one", security: [{ session: [] }], parameters: [{ name: "id", in: "path", required: true, schema: { type: "string" } }], responses: { 201: okJson({ type: "object" }), ...problemRefs(401, 404) } } },
    "/v1/usage/daily": { get: { tags: ["Account"], operationId: "dailyUsage", summary: "Usage per day", security: [{ session: [] }], parameters: [{ name: "days", in: "query", schema: { type: "integer", minimum: 1, maximum: 90, default: 30 } }], responses: { 200: okJson({ type: "object" }), ...problemRefs(401) } } },
    "/v1/billing/checkout": { post: { tags: ["Account"], operationId: "buyCredit", summary: "Buy credit (Stripe Checkout)", security: [{ session: [] }],
      requestBody: { content: { "application/json": { schema: { type: "object", required: ["amount_cents"], properties: { amount_cents: { type: "integer", minimum: 1000 }, save_card_for_auto_topup: { type: "boolean" } } } } } },
      responses: { 200: okJson({ type: "object", properties: { url: { type: "string" } } }), ...problemRefs(400, 401) } } },
    "/v1/billing/portal": { post: { tags: ["Account"], operationId: "billingPortal", summary: "Invoices and cards (Stripe customer portal)", security: [{ session: [] }], responses: { 200: okJson({ type: "object", properties: { url: { type: "string" } } }), ...problemRefs(401) } } },
    "/v1/billing/refund": { post: { tags: ["Account"], operationId: "refundCredit", summary: "Refund unused credit", security: [{ session: [] }], responses: { 200: okJson({ type: "object" }), ...problemRefs(400, 401) } } },
    "/v1/programs": { get: { tags: ["Account"], operationId: "getProgram", summary: "Free program status", security: [{ session: [] }], responses: { 200: okJson({ type: "object" }), ...problemRefs(401) } } },
    "/v1/programs/apply": { post: { tags: ["Account"], operationId: "applyProgram", summary: "Apply for a free program (open source, nonprofit, student)", security: [{ session: [] }],
      description: "Open source: a public repo under an OSI-approved licence; add .well-known/privatize-verify.txt with the code you get back, then call /v1/programs/verify. Nonprofit: name, registration number, country and a public registry link, reviewed by a person. Student: a school email address, confirmed by a link; we keep only the school's domain. Not for commercial products.",
      requestBody: { content: { "application/json": { schema: { oneOf: [
        { type: "object", required: ["program", "repo"], properties: { program: { const: "open_source" }, repo: { type: "string", example: "theokayco/privatize" } } },
        { type: "object", required: ["program", "org_name", "registration_number", "country", "registry_url"], properties: { program: { const: "nonprofit" }, org_name: { type: "string" }, registration_number: { type: "string" }, country: { type: "string" }, registry_url: { type: "string", format: "uri" } } },
        { type: "object", required: ["program", "school_email"], properties: { program: { const: "student" }, school_email: { type: "string", format: "email" } } }] } } } },
      responses: { 200: okJson({ type: "object" }), ...problemRefs(400, 401, 409) } } },
    "/v1/programs/verify": { post: { tags: ["Account"], operationId: "verifyProgram", summary: "Check the open-source repo now", security: [{ session: [] }], responses: { 200: okJson({ type: "object" }), ...problemRefs(400, 401) } } },
    "/v1/programs/student/confirm": { post: { tags: ["Account"], operationId: "confirmStudent", summary: "Confirm a school address", security: [{ session: [] }],
      requestBody: { content: { "application/json": { schema: { type: "object", required: ["token"], properties: { token: { type: "string" } } } } } }, responses: { 200: okJson({ type: "object" }), ...problemRefs(400, 401) } } },
    "/v1/cli/checkout": { post: { tags: ["CLI Pro"], operationId: "cliCheckout", summary: "Start a CLI Pro upgrade", security: [],
      requestBody: { content: { "application/json": { schema: { type: "object", properties: { plan: { enum: ["monthly", "yearly"] }, email: { type: "string" } } } } } },
      responses: { 200: okJson({ type: "object", properties: { claim_code: { type: "string" }, checkout_url: { type: "string" } } }) } } },
    "/v1/cli/claim/{code}": { get: { tags: ["CLI Pro"], operationId: "cliClaim", summary: "Collect the licence key after paying", security: [],
      parameters: [{ name: "code", in: "path", required: true, schema: { type: "string" } }],
      responses: { 200: okJson({ type: "object" }), 202: { description: "Not paid yet; ask again in 2 seconds." }, ...problemRefs(404) } } },
    "/v1/cli/recover": { post: { tags: ["CLI Pro"], operationId: "cliRecover", summary: "Email a new licence key", security: [],
      requestBody: { content: { "application/json": { schema: { type: "object", required: ["email"], properties: { email: { type: "string" } } } } } }, responses: { 200: okJson({ type: "object" }) } } },
    "/v1/cli/feed": { get: { tags: ["CLI Pro"], operationId: "cliFeed", summary: "Hourly scam feed for Pi-hole and AdGuard Home", responses: { 200: { description: "One domain a line", content: { "text/plain": { schema: { type: "string" } } } }, ...problemRefs(401, 402, 403) } } },
    "/mcp": { post: { tags: ["MCP"], operationId: "mcp", summary: "MCP server (Streamable HTTP)",
      description: "JSON-RPC 2.0. Tools: lookup_domain, lookup_domains, check_link, get_company, search_companies. Calls count like the REST API.",
      requestBody: { content: { "application/json": { schema: { type: "object" } } } }, responses: { 200: okJson({ type: "object" }), 202: { description: "Notification accepted" } } } },
  },
  components: {
    securitySchemes: {
      bearer: { type: "http", scheme: "bearer", description: "`pvz_live_sk_…` (secret, server only), `pvz_live_pk_…` (publishable, browsers, allowed sites only), `pvz_test_…` (fixtures, free), or the demo key." },
      session: { type: "http", scheme: "bearer", description: "`pvz_sess_…` from email sign-in. Dashboard only." },
    },
    parameters: { IdempotencyKey: { name: "Idempotency-Key", in: "header", schema: { type: "string", maxLength: 255 }, description: "Retry safely: a repeat with the same key and body within 24 hours isn't counted again." } },
    headers: {
      RequestId: { description: "Quote it when you write to us.", schema: { type: "string" } },
      RateLimitLimit: { schema: { type: "integer" } }, RateLimitRemaining: { schema: { type: "integer" } }, RateLimitReset: { description: "Seconds until the window resets.", schema: { type: "integer" } },
    },
    responses: Object.fromEntries([[400, "BadRequest"], [401, "Unauthorized"], [402, "PaymentRequired"], [403, "Forbidden"], [404, "NotFound"], [409, "Conflict"], [429, "TooManyRequests"]]
      .map(([s, n]) => [n, { description: { 400: "Bad request", 401: "Missing or wrong key", 402: "Free allowance used and no credit, or spend cap reached", 403: "Key not allowed here", 404: "Not found", 409: "Idempotency key reused with a different body", 429: "Too many requests" }[s],
        content: { "application/problem+json": { schema: ref("Problem") } } }])),
    schemas: {
      Problem: { type: "object", description: "RFC 9457 problem details.", required: ["type", "title", "status", "code"], properties: {
        type: { type: "string", format: "uri" }, title: { type: "string" }, status: { type: "integer" }, detail: { type: "string" }, code: { type: "string" }, request_id: { type: "string" }, param: { type: "string" } },
        example: { type: DOCS + "/errors#insufficient_credit", title: "This account's free allowance for the month is used up and it has no credit left.", status: 402, code: "insufficient_credit", request_id: "req_8fK2" } },
      Source: { type: "object", properties: { name: { type: "string" }, url: { type: "string" }, license: { type: "string" } } },
      Role: { type: "string", enum: ["social", "ads", "exchange", "broker", "location", "attribution", "analytics", "replay", "messaging", "measurement", "crash", "apple", "applelocation", "scam", "service", "other"] },
      CompanySummary: { type: "object", properties: { id: { type: ["string", "null"] }, name: { type: "string" }, parent: { type: ["string", "null"] }, role: ref("Role"), role_label: { type: "string" },
        risk: { type: ["string", "null"], enum: ["high", "medium", "low", null], description: "Privatize's rating of this kind of service, not a finding about the company." }, rated: { type: "boolean" }, url: { type: "string" } } },
      Domain: { type: "object", properties: {
        object: { const: "domain" }, host: { type: "string" }, data_collector: { type: "boolean" },
        kind: { enum: ["data_collector", "scam", "adult", "gambling", "service", "unlisted", "protected"] },
        lists: { type: "array", items: { enum: ["data_collectors", "scam", "adult", "gambling"] } },
        match: { type: ["object", "null"], properties: { list: { type: "string" }, name: { type: "string" }, match: { enum: ["exact", "domain"] } } },
        company: { oneOf: [ref("CompanySummary"), { type: "null" }] }, ...stamp },
        example: { object: "domain", host: "graph.facebook.com", data_collector: true, kind: "data_collector", lists: ["data_collectors"], match: { list: "data_collectors", name: "graph.facebook.com", match: "exact" },
          company: { id: "meta", name: "Meta", parent: null, role: "social", role_label: "Social network", risk: "high", rated: true, url: "/v1/company/meta" }, list_version: "2026-12-14", updated_at: "2026-12-20T14:00:00Z", sources: [] } },
      Company: { type: "object", properties: { object: { const: "company" }, id: { type: "string" }, name: { type: "string" }, parent: { type: ["string", "null"] }, data_collector: { type: "boolean" },
        role: ref("Role"), role_label: { type: "string" }, risk: { type: ["string", "null"] }, does: { type: "string" }, typically_collects: { type: "array", items: { type: "string" } },
        domains: { type: "array", items: { type: "string" } }, sdks: { type: "array", items: { type: "string" } }, ...stamp } },
      LinkCheck: { type: "object", properties: { object: { const: "link_check" }, host: { type: "string" }, verdict: { enum: ["listed", "not_listed"] },
        match: { type: ["object", "null"], properties: { name: { type: "string" }, match: { enum: ["exact", "domain"] }, lists: { type: "array", items: { type: "string" } } } }, note: { type: "string" }, ...stamp } },
      HashRange: { type: "object", properties: { object: { const: "hash_range" }, prefix: { type: "string" }, hash: { const: "sha256" }, padded: { type: "boolean" }, count: { type: "integer" },
        matches: { type: "array", items: { type: "object", properties: { suffix: { type: "string", description: "The other 59 hex characters." }, lists: { type: "array", items: { type: "string" }, description: "Empty for padding." } } } }, ...stamp } },
      Account: { type: "object" },
    },
  },
};

function samples(method, path, body) {
  const url = API + path;
  const curl = `curl ${method === "POST" ? "-X POST " : ""}${url} \\\n  -H "Authorization: Bearer $PRIVATIZE_KEY"${body ? ` \\\n  -H "Content-Type: application/json" \\\n  -d '${JSON.stringify(body)}'` : ""}`;
  return [{ lang: "curl", source: curl }];
}

// --- A tiny YAML writer (enough for this file).
function yaml(v, ind = "") {
  if (v === null) return "null";
  if (Array.isArray(v)) return v.length ? v.map((x) => `\n${ind}- ${yaml(x, ind + "  ").replace(/^\n\s*/, "")}`).join("") : "[]";
  if (typeof v === "object") { const e = Object.entries(v); return e.length ? e.map(([k, x]) => `\n${ind}${/^[A-Za-z0-9_$./{}-]+$/.test(k) && !/^\d/.test(k) ? k : JSON.stringify(k)}:${typeof x === "object" && x !== null && (Array.isArray(x) ? x.length : Object.keys(x).length) ? yaml(x, ind + "  ") : " " + yaml(x, ind + "  ")}`).join("") : "{}"; }
  if (typeof v === "string") return /^[A-Za-z][\w .,()'/-]*$/.test(v) && !/: |^(true|false|null|yes|no)$/i.test(v) && !v.includes("\n") ? v : JSON.stringify(v);
  return String(v);
}

writeFileSync(join(HERE, "openapi.json"), JSON.stringify(spec, null, 2) + "\n");
writeFileSync(join(HERE, "openapi.yaml"), "# Privatize API — OpenAPI 3.1. Generated by openapi/build.mjs." + yaml(spec) + "\n");

// --- Bruno collection (folders of .bru files).
const bru = join(HERE, "bruno");
rmSync(bru, { recursive: true, force: true });
mkdirSync(join(bru, "environments"), { recursive: true });
writeFileSync(join(bru, "bruno.json"), JSON.stringify({ version: "1", name: "Privatize API", type: "collection" }, null, 2));
writeFileSync(join(bru, "environments", "Demo.bru"), `vars {\n  base: ${API}\n  key: ${DEMO}\n}\n`);
writeFileSync(join(bru, "environments", "Local.bru"), `vars {\n  base: http://localhost:8917\n  key: ${DEMO}\n}\n`);
let seq = 1;
for (const [path, ops] of Object.entries(spec.paths)) for (const [method, op] of Object.entries(ops)) {
  if (op.tags[0] === "Account") continue;
  const example = path.replace("{host}", "graph.facebook.com").replace("{id}", "appsflyer").replace("{prefix}", "a94a8").replace("{site}", "privatize.app").replace("{code}", "clm_example");
  const q = path === "/v1/check" ? "?url=https://example.com/login" : "";
  const body = op.requestBody?.content?.["application/json"]?.example;
  writeFileSync(join(bru, `${op.operationId}.bru`), `meta {\n  name: ${op.summary}\n  type: http\n  seq: ${seq++}\n}\n\n${method} {\n  url: {{base}}${example}${q}\n  body: ${body ? "json" : "none"}\n  auth: bearer\n}\n\nauth:bearer {\n  token: {{key}}\n}\n${body ? `\nbody:json {\n  ${JSON.stringify(body)}\n}\n` : ""}\ndocs {\n  ${(op.description || op.summary).replace(/\n/g, "\n  ")}\n}\n`);
}

// --- llms.txt: what an AI assistant needs to use the API well.
writeFileSync(join(HERE, "llms.txt"), `# Privatize API

> Find and block data collectors. Look up which company is behind an address (graph.facebook.com → Meta, a social network), check links against an hourly scam feed, and read company profiles. Free every month: 100,000 lookups and 10,000 link checks.

Base URL: ${API} — auth: \`Authorization: Bearer <key>\`. Demo key for trying (10 requests a minute): ${DEMO}
Words: "data collectors" are companies that collect data about people; "tracking requests" are a device's tries to reach them.
Every answer carries list_version, updated_at and sources. Errors are RFC 9457 problem+json with a \`code\`.

## Endpoints
- GET /v1/domain/{host}: one lookup. Answer: host, data_collector, kind (data_collector|scam|adult|gambling|service|unlisted|protected), lists, match, company {id, name, parent, role, role_label, risk}.
- POST /v1/domains {"domains": [...]}: up to 1,000; each different domain counts once. Idempotency-Key supported.
- GET /v1/check?url=...: verdict listed|not_listed. "not_listed" doesn't prove a link is safe.
- GET /v1/check/range/{5 hex}: private check. SHA-256 the host and each parent domain; compare returned suffixes locally.
- GET /v1/company/{id}: profile with does, typically_collects, domains, sdks. Risk rates the kind of service, not the company.
- GET /v1/companies?q=&role=: search.
- GET /v1/sdks: tracking SDKs by package name (npm, CocoaPods, SwiftPM, Gradle, PyPI, pub).
- GET /v1/snapshot: free offline data (gzip JSON).
- POST /mcp: MCP server (${API}/mcp) (tools lookup_domain, lookup_domains, check_link, get_company, search_companies).

## Docs
- [Quickstart](${DOCS}/quickstart)
- [API reference](${DOCS}/api)
- [OpenAPI 3.1](${API}/openapi.json)
- [Testing with test keys](${DOCS}/testing)
- [Errors](${DOCS}/errors)
- [Pricing](${PRICING})
- [CLI](${GH}/tree/main/cli)
- [Company map and lists (CC BY-SA 4.0)](${GH}/tree/main/lists)
- [Free programs for open source, nonprofits and students](${DOCS}/programs)
`);
console.log("openapi.json, openapi.yaml, bruno/, llms.txt written");
