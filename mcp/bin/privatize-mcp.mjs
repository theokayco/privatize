#!/usr/bin/env node
// privatize-mcp: the Privatize MCP server over stdio. See README.md for client set-up.
import { serve, VERSION } from "../lib/server.mjs";

const arg = process.argv[2];
if (arg === "--version" || arg === "-v") { console.log(VERSION); process.exit(0); }
if (arg === "--help" || arg === "-h") {
  console.log(`privatize-mcp ${VERSION}: an MCP server (stdio) that names the companies behind addresses.

Run it from an MCP client, for example:  claude mcp add privatize -- npx -y @privatize/mcp

Environment
  PRIVATIZE_API_KEY    Optional. Lookups then ask the API, and check_link works (private range check).
  PRIVATIZE_API_BASE   Optional. Another API base, for example a local one.
  PRIVATIZE_LOOKUPS    "offline" keeps lookups offline even with a key.`);
  process.exit(0);
}
serve();
