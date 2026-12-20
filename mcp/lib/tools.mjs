// The tools this local server offers: the same names, descriptions, input schemas and annotations as the remote
// server at api.privatize.net/mcp, so an agent sees the same thing either way. check_link adds how its privacy works here.

export const PROTOCOL_VERSIONS = ["2025-11-25", "2025-06-18", "2025-03-26"];

export const TOOLS = [
  { name: "lookup_domain", title: "Who is behind this address?",
    description: "Names the company behind a domain or hostname (for example graph.facebook.com → Meta), what kind of service it is, whether it is a data collector, and which Privatize lists name it.",
    inputSchema: { type: "object", properties: { host: { type: "string", description: "A domain, hostname or URL." } }, required: ["host"] },
    annotations: { readOnlyHint: true, openWorldHint: false } },
  { name: "lookup_domains", title: "Who is behind these addresses?",
    description: "Looks up to 1,000 domains at once, for example from a DNS or Pi-hole log, and names the companies behind them.",
    inputSchema: { type: "object", properties: { hosts: { type: "array", items: { type: "string" }, maxItems: 1000 } }, required: ["hosts"] },
    annotations: { readOnlyHint: true, openWorldHint: false } },
  { name: "check_link", title: "Is this link a scam?",
    description: "Checks a link against Privatize's scam, phishing and malware feed, updated hourly. Answers 'listed' with the lists that name it, or 'not_listed'. Not being listed doesn't prove a link is safe. Privatize can't see the link: this server sends only the first 5 characters of a SHA-256 hash and compares the answers on this computer. Needs a Privatize API key (PRIVATIZE_API_KEY).",
    inputSchema: { type: "object", properties: { url: { type: "string", description: "The link to check." } }, required: ["url"] },
    annotations: { readOnlyHint: true, openWorldHint: false } },
  { name: "get_company", title: "Company profile",
    description: "A company's profile from the Privatize company map: what kind of service it is, its parent company, its domains, its SDKs, and what services like it typically collect.",
    inputSchema: { type: "object", properties: { id: { type: "string", description: "A company id such as meta, google-ads or appsflyer." } }, required: ["id"] },
    annotations: { readOnlyHint: true, openWorldHint: false } },
  { name: "search_companies", title: "Find companies",
    description: "Finds companies in the Privatize company map by name, domain or kind of service (role: social, ads, exchange, broker, location, attribution, analytics, replay, messaging, measurement, crash).",
    inputSchema: { type: "object", properties: { q: { type: "string" }, role: { type: "string" } } },
    annotations: { readOnlyHint: true, openWorldHint: false } },
];
