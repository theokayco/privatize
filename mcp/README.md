# Privatize MCP server

**Name the companies your house talks to**, from inside Claude, Cursor, VS Code or any MCP client.

Ask your agent "who is behind graph.facebook.com?" and it answers *Meta, a social network, a data collector*. Ask it to
check a link before you open it, or to explain what AppsFlyer is. Answers come from the Privatize company map and
public lists, with `list_version`, `updated_at` and `sources` on every answer.

- **Offline by default.** Lookups and company profiles answer from a copy of the lists bundled in the package. No
  network, no account, no key.
- **Online with a key.** Set `PRIVATIZE_API_KEY` and lookups ask the Privatize API (fresh lists), and `check_link`
  works.
- **Private link checks.** `check_link` hashes the link's host and each parent domain with SHA-256, sends only the
  first 5 characters of a hash, and compares the answers on your computer. Privatize can't see the link.
- Nothing you look up is logged, by this server or by the API.

## Tools

| Tool | What it does | Needs a key |
|---|---|---|
| `lookup_domain` | The company behind a domain, hostname or URL, what kind of service it is, whether it is a data collector, which lists name it. | No |
| `lookup_domains` | Up to 1,000 at once, for example from a DNS or Pi-hole log. | No |
| `check_link` | Is this link on the scam, phishing and malware feed (updated hourly)? `listed` or `not_listed`. Not being listed doesn't prove a link is safe. | Yes |
| `get_company` | A company's profile: kind of service, parent, domains, SDKs, what services like it typically collect. | No |
| `search_companies` | Find companies by name, domain or kind of service (`role`). | No |

The tools, their descriptions and their answers are the same as the remote server's at
`https://api.privatize.net/mcp`.

## Set up

Node 20 or later. The key is optional everywhere below: leave the `env` block out to stay fully offline.

### Claude Code

```sh
claude mcp add privatize -- npx -y @privatize/mcp

# with a key (lookups online, link checks on)
claude mcp add privatize -e PRIVATIZE_API_KEY=pvz_live_sk_... -- npx -y @privatize/mcp

# or the remote server, nothing to install
claude mcp add --transport http privatize https://api.privatize.net/mcp --header "Authorization: Bearer pvz_live_sk_..."
```

### Claude Desktop

Settings → Developer → Edit Config, then add to `claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "privatize": {
      "command": "npx",
      "args": ["-y", "@privatize/mcp"],
      "env": { "PRIVATIZE_API_KEY": "pvz_live_sk_..." }
    }
  }
}
```

Restart Claude Desktop. Without a key, drop the `env` line.

### Cursor

`~/.cursor/mcp.json` (or `.cursor/mcp.json` in a project):

```json
{
  "mcpServers": {
    "privatize": {
      "command": "npx",
      "args": ["-y", "@privatize/mcp"],
      "env": { "PRIVATIZE_API_KEY": "pvz_live_sk_..." }
    }
  }
}
```

Remote instead:

```json
{
  "mcpServers": {
    "privatize": {
      "url": "https://api.privatize.net/mcp",
      "headers": { "Authorization": "Bearer pvz_live_sk_..." }
    }
  }
}
```

### VS Code

`.vscode/mcp.json`. VS Code asks for the key once and keeps it in its secret storage:

```json
{
  "inputs": [
    { "type": "promptString", "id": "privatize-key", "description": "Privatize API key (optional)", "password": true }
  ],
  "servers": {
    "privatize": {
      "type": "stdio",
      "command": "npx",
      "args": ["-y", "@privatize/mcp"],
      "env": { "PRIVATIZE_API_KEY": "${input:privatize-key}" }
    }
  }
}
```

Remote instead:

```json
{
  "servers": {
    "privatize": {
      "type": "http",
      "url": "https://api.privatize.net/mcp",
      "headers": { "Authorization": "Bearer ${input:privatize-key}" }
    }
  }
}
```

### The remote server

`https://api.privatize.net/mcp` speaks Streamable HTTP (JSON answers) with `Authorization: Bearer <key>`. Use a secret
key from your dashboard, never a publishable one. The public docs demo key works for trying it out (10 requests a
minute). Each tool call counts like the REST API: a lookup or a link check.

## Settings

| Variable | |
|---|---|
| `PRIVATIZE_API_KEY` | Optional. Lookups then ask the API, and `check_link` works. |
| `PRIVATIZE_API_BASE` | Optional. Another API base, for example `http://localhost:8917` for a local API. |
| `PRIVATIZE_LOOKUPS` | `offline` keeps lookups offline even with a key (only link checks go online). |

## Keys and prices

Free every month: 100,000 lookups and 10,000 link checks, no card. Open-source projects, nonprofits and students get
a larger free tier. Offline lookups don't count at all. Keys and pricing: https://developer.privatize.net/dashboard ·
https://developer.privatize.net/pricing · docs: https://developer.privatize.net/docs

## Protocol

MCP over stdio: newline-delimited JSON-RPC 2.0 on stdin and stdout, logs on stderr only. Protocol versions
2025-11-25, 2025-06-18 and 2025-03-26. Methods: `initialize`, `notifications/initialized`, `ping`, `tools/list`,
`tools/call`. Tool results carry both text content and `structuredContent`.

## Development

```sh
npm run prepare       # copy lookup.mjs and the offline snapshot from ../lists (kept if ../lists isn't there)
npm run sync-config   # rewrite lib/hosts.mjs from ../platform.json
npm test              # offline session over stdio; online and remote tests when a local API runs on :8917
```

Hosts live in one file, `lib/hosts.mjs`, generated from the platform's `platform.json`.

## Registry listing (draft)

`server.json` is a draft for the official MCP registry as `io.github.theokayco/privatize`. It is marked DRAFT
until it's listed. `package.json` carries the matching `mcpName` and `"private": true`, so it
can't be published to npm by accident.

## Dependencies

None. The JSON-RPC stdio transport is about 60 lines in `lib/server.mjs`.

## Licence

Code: MIT, Copyright 2026 The Okay Company. The bundled lists: see `sources` in any answer (company map CC BY-SA 4.0; AdAway CC BY 3.0; ShadowWhisperer Unlicense).
