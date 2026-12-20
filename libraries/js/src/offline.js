// Offline lookups: answer lookupDomain on this machine from the weekly snapshot, with the same algorithm as the API.
// Nothing you look up leaves the machine. Standard library only (DecompressionStream, fetch; node:fs only for paths).
// MIT License. Copyright 2026 The Okay Company.

import { fromSnapshot } from "./lookup.mjs";
import { InvalidRequestError, PrivatizeError, APIConnectionError } from "./errors.js";
import { DEFAULT_BASE_URL } from "./hosts.js";
import { VERSION, MAX_BATCH } from "./index.js";

const env = (name) => (typeof process !== "undefined" && process.env ? process.env[name] : undefined) || undefined;

/** A loaded snapshot. Make one with loadSnapshot(). */
export class OfflineLookup {
  constructor(snapshot) {
    if (!snapshot || typeof snapshot !== "object" || !snapshot.lists || !Array.isArray(snapshot.companies)) {
      throw new InvalidRequestError({ code: "invalid_snapshot", title: "That isn't a Privatize snapshot." });
    }
    const { lookup, meta } = fromSnapshot(snapshot);
    this._lookup = lookup;
    this.list_version = snapshot.list_version;
    this.map_version = snapshot.map_version ?? null;
    this.updated_at = snapshot.updated_at;
    this.sources = snapshot.sources ?? [];
    this.companyCount = meta.companies.size;
  }

  /** The same answer GET /v1/domain/{host} gives, worked out here. */
  async lookupDomain(host) {
    const r = await this._lookup(host);
    if (r.error) throw new InvalidRequestError({ code: "invalid_host", title: "That isn't a domain or hostname.", param: "host" });
    return { object: "domain", ...r, list_version: this.list_version, updated_at: this.updated_at, sources: this.sources };
  }

  /** The same answer POST /v1/domains gives (repeats answered once, invalid names marked), worked out here. */
  async lookupDomains(hosts) {
    if (!Array.isArray(hosts) || !hosts.length) throw new InvalidRequestError({ code: "missing_domains", title: "Send at least one domain.", param: "domains" });
    if (hosts.length > MAX_BATCH) throw new InvalidRequestError({ code: "too_many_domains", title: `At most ${MAX_BATCH} domains a request.`, param: "domains" });
    const unique = [...new Set(hosts.map((d) => String(d).trim().toLowerCase()))];
    const data = [];
    for (const d of unique) { const r = await this._lookup(d); data.push(r.error ? { host: d, error: "invalid_host" } : r); }
    return { object: "list", count: data.length, counted: 0, data, list_version: this.list_version, updated_at: this.updated_at, sources: this.sources };
  }
}

/**
 * Loads a snapshot.
 *   await loadSnapshot("./privatize-snapshot.json.gz")   // a file you downloaded (gzip or plain JSON)
 *   await loadSnapshot(bytes)                             // Uint8Array / ArrayBuffer
 *   await loadSnapshot()                                  // downloads it from GET /v1/snapshot (free)
 */
export async function loadSnapshot(source, options = {}) {
  let bytes;
  if (source === undefined || source === null) bytes = await downloadSnapshot(options);
  else if (source instanceof Uint8Array) bytes = source;
  else if (source instanceof ArrayBuffer) bytes = new Uint8Array(source);
  else if (typeof source === "object" && !(source instanceof URL)) return new OfflineLookup(source); // already parsed
  else {
    const { readFile } = await import("node:fs/promises");
    bytes = new Uint8Array(await readFile(source));
  }
  return new OfflineLookup(JSON.parse(await gunzipText(bytes)));
}

/** Downloads the snapshot's gzip bytes. Saves them too when `saveTo` (a path) is given. */
export async function downloadSnapshot({ baseUrl, apiKey, fetch: f, saveTo, timeout = 120_000 } = {}) {
  const base = String(baseUrl ?? env("PRIVATIZE_API_BASE") ?? DEFAULT_BASE_URL).replace(/\/+$/, "");
  const key = apiKey ?? env("PRIVATIZE_API_KEY");
  const headers = { Accept: "application/gzip" };
  if (key) headers.Authorization = `Bearer ${key}`;
  if (typeof document === "undefined") headers["User-Agent"] = `privatize-js/${VERSION}`;
  let res;
  try {
    res = await (f ?? globalThis.fetch)(base + "/v1/snapshot", { headers, signal: AbortSignal.timeout(timeout) });
  } catch (e) {
    throw new APIConnectionError({ code: "connection_error", title: "Couldn't download the snapshot.", detail: String(e?.message ?? e), cause: e });
  }
  if (!res.ok) throw PrivatizeError.fromResponse(res.status, await res.json().catch(() => null), res.headers);
  const bytes = new Uint8Array(await res.arrayBuffer());
  if (saveTo) { const { writeFile } = await import("node:fs/promises"); await writeFile(saveTo, bytes); }
  return bytes;
}

async function gunzipText(bytes) {
  if (bytes[0] !== 0x1f || bytes[1] !== 0x8b) return new TextDecoder().decode(bytes); // plain JSON
  const stream = new Blob([bytes]).stream().pipeThrough(new DecompressionStream("gzip"));
  return await new Response(stream).text();
}
