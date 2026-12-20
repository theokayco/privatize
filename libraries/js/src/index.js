// Privatize API client for JavaScript and TypeScript. Name the companies your house talks to.
// Works in Node 20+, Deno, Bun, browsers and Workers. Standard library only.
// MIT License. Copyright 2026 The Okay Company.

import {
  PrivatizeError, InvalidRequestError, AuthenticationError, InsufficientCreditError, PermissionDeniedError,
  NotFoundError, ConflictError, RateLimitError, APIError, APIConnectionError,
} from "./errors.js";
import { linkCandidates, sha256hex } from "./lookup.mjs";
import { DEFAULT_BASE_URL, DOCS_URL } from "./hosts.js";

export const VERSION = "0.1.0";
export const MAX_BATCH = 1000;
const RETRY_STATUS = new Set([429, 500, 502, 503, 504]);
const NOTE_LISTED = "On a public scam, phishing or malware list. Lists can be wrong.";
const NOTE_NOT_LISTED = "Not on our lists. That doesn't prove it's safe.";

const env = (name) => (typeof process !== "undefined" && process.env ? process.env[name] : undefined) || undefined;
const isBrowser = typeof document !== "undefined";
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const uuid = () => globalThis.crypto?.randomUUID?.() ?? `${Date.now().toString(16)}-${Math.random().toString(16).slice(2)}`;

export class Privatize {
  /**
   * new Privatize("pvz_live_sk_…") or new Privatize({ apiKey, baseUrl, timeout, maxRetries }).
   * Without a key, PRIVATIZE_API_KEY is used; without a base URL, PRIVATIZE_API_BASE, then the production API.
   */
  constructor(apiKeyOrOptions, options = {}) {
    const opts = typeof apiKeyOrOptions === "object" && apiKeyOrOptions !== null ? apiKeyOrOptions : { ...options, apiKey: apiKeyOrOptions };
    const apiKey = opts.apiKey ?? env("PRIVATIZE_API_KEY");
    if (!apiKey || typeof apiKey !== "string") {
      throw new AuthenticationError({ code: "missing_key", title: "No API key.",
        detail: `Pass one to new Privatize("pvz_…") or set PRIVATIZE_API_KEY. Get a free key, or try the demo key, at ${DOCS_URL}.` });
    }
    this.apiKey = apiKey;
    this.baseUrl = String(opts.baseUrl ?? env("PRIVATIZE_API_BASE") ?? DEFAULT_BASE_URL).replace(/\/+$/, "");
    this.timeout = opts.timeout ?? 30_000;
    this.maxRetries = opts.maxRetries ?? 2;
    this.initialRetryDelay = opts.initialRetryDelay ?? 500;
    this.maxRetryDelay = opts.maxRetryDelay ?? 8_000;
    this.maxRetryAfter = opts.maxRetryAfter ?? 60_000;
    this._fetch = opts.fetch ?? globalThis.fetch.bind(globalThis);
    Object.defineProperty(this, "apiKey", { enumerable: false }); // keep the key out of console.log
  }

  /** True for pvz_test_ keys: fixed fixture answers, never billed. */
  get testMode() { return this.apiKey.startsWith("pvz_test_"); }

  /** Which company is behind an address, and which lists name it. */
  lookupDomain(host, options = {}) {
    if (typeof host !== "string" || !host.trim()) return Promise.reject(localError("invalid_host", "That isn't a domain or hostname.", "host"));
    return this._request("GET", `/v1/domain/${encodeURIComponent(host.trim())}`, options);
  }

  /** Up to 1,000 addresses in one request. Safe to retry: an Idempotency-Key is sent (and reused on retries). */
  lookupDomains(hosts, options = {}) {
    if (!Array.isArray(hosts) || hosts.length === 0) return Promise.reject(localError("missing_domains", "Send at least one domain.", "domains"));
    if (hosts.length > MAX_BATCH) return Promise.reject(localError("too_many_domains", `At most ${MAX_BATCH} domains a request.`, "domains"));
    return this._request("POST", "/v1/domains", { ...options, body: { domains: hosts }, idempotencyKey: options.idempotencyKey ?? uuid() });
  }

  /** Checks a link against public scam, phishing and malware lists. We see the link; for privacy use checkLinkPrivately. */
  checkLink(url, options = {}) {
    if (typeof url !== "string" || !url.trim()) return Promise.reject(localError("missing_url", "Add the link to check.", "url"));
    return this._request("GET", "/v1/check", { ...options, query: { url } });
  }

  /**
   * The same answer as checkLink, but we can't see what you check. The link's host and each parent domain are hashed
   * here (SHA-256); only the first 5 hex characters of a hash are sent, with padding, and the answers are compared here.
   */
  async checkLinkPrivately(url, options = {}) {
    const candidates = linkCandidates(url);
    if (!candidates.length) throw localError("invalid_url", "That isn't a link we can check.", "url");
    const ranges = new Map();
    let last = null, match = null;
    for (const name of candidates) {
      const hash = await sha256hex(name);
      const prefix = hash.slice(0, 5);
      if (!ranges.has(prefix)) {
        last = await this._request("GET", `/v1/check/range/${prefix}`, { ...options, headers: { "Privatize-Padding": "true" } });
        ranges.set(prefix, last);
      }
      const hit = ranges.get(prefix).matches?.find((m) => m.suffix === hash.slice(5) && m.lists?.length > 0);
      if (hit) { match = { name, match: name === candidates[0] ? "exact" : "domain", lists: hit.lists }; break; }
    }
    const out = { object: "link_check", host: candidates[0], verdict: match ? "listed" : "not_listed", match,
      note: match ? NOTE_LISTED : NOTE_NOT_LISTED, private: true,
      list_version: last.list_version, updated_at: last.updated_at, sources: last.sources };
    return attach(out, last.lastResponse);
  }

  /** A company's profile: what it does, what it typically collects, its domains and SDKs. */
  getCompany(id, options = {}) {
    if (typeof id !== "string" || !id) return Promise.reject(localError("invalid_id", "Pass a company id, like \"meta\".", "id"));
    return this._request("GET", `/v1/company/${encodeURIComponent(id)}`, options);
  }

  /**
   * One page of companies: `await client.listCompanies({ role: "ads" })`.
   * Every company, page after page: `for await (const c of client.listCompanies({ role: "ads" })) …`.
   */
  listCompanies(params = {}, options = {}) {
    const page = (startingAfter) => this._request("GET", "/v1/companies", { ...options,
      query: { q: params.q, role: params.role, limit: params.limit, starting_after: startingAfter } });
    const first = page(params.startingAfter);
    first.catch(() => {}); // the error surfaces wherever the page is awaited or iterated
    const iterate = async function* () {
      let current = await first;
      for (;;) {
        for (const c of current.data) yield c;
        if (!current.has_more || current.data.length === 0) return;
        current = await page(current.data[current.data.length - 1].id);
      }
    };
    first[Symbol.asyncIterator] = iterate;
    first.autoPagingToArray = async ({ limit = 10_000 } = {}) => {
      const all = [];
      for await (const c of iterate()) { all.push(c); if (all.length >= limit) break; }
      return all;
    };
    return first;
  }

  /** Tracking SDKs by package name per ecosystem, with hints for Apple's privacy label and Google's Data safety form. */
  sdks(options = {}) { return this._request("GET", "/v1/sdks", options); }

  /** The versions of the weekly lists, the company map and the hourly link feed. */
  listsVersion(options = {}) { return this._request("GET", "/v1/lists/version", options); }

  /** The offline snapshot as gzip bytes (see @privatize/api/offline to answer lookups locally). */
  downloadSnapshot(options = {}) { return this._request("GET", "/v1/snapshot", { ...options, raw: true }); }

  // -----------------------------------------------------------------------------------------------------------
  async _request(method, path, { query, body, headers = {}, idempotencyKey, signal, raw = false, timeout } = {}) {
    let url = this.baseUrl + path;
    if (query) {
      const qs = new URLSearchParams();
      for (const [k, v] of Object.entries(query)) if (v !== undefined && v !== null && v !== "") qs.set(k, String(v));
      const s = qs.toString();
      if (s) url += "?" + s;
    }
    const h = { Authorization: `Bearer ${this.apiKey}`, Accept: raw ? "application/gzip" : "application/json", ...headers };
    if (!isBrowser) h["User-Agent"] = `privatize-js/${VERSION}`;
    if (body !== undefined) h["Content-Type"] = "application/json";
    if (idempotencyKey) h["Idempotency-Key"] = idempotencyKey; // the same key on every retry
    const payload = body === undefined ? undefined : JSON.stringify(body);

    for (let attempt = 0; ; attempt++) {
      const canRetry = attempt < this.maxRetries;
      let res;
      const ctrl = new AbortController();
      const onAbort = () => ctrl.abort(signal.reason);
      signal?.addEventListener?.("abort", onAbort, { once: true });
      const timer = setTimeout(() => ctrl.abort(new Error("timeout")), timeout ?? this.timeout);
      try {
        res = await this._fetch(url, { method, headers: h, body: payload, signal: ctrl.signal });
        if (res.ok) {
          const data = raw ? new Uint8Array(await res.arrayBuffer()) : await res.json();
          return raw ? data : attach(data, responseInfo(res));
        }
        const problem = await res.json().catch(() => null);
        const retryAfter = retryAfterMs(res.headers, problem);
        if (RETRY_STATUS.has(res.status) && canRetry && (retryAfter ?? 0) <= this.maxRetryAfter) {
          await sleep(retryAfter ?? this._backoff(attempt));
          continue;
        }
        throw PrivatizeError.fromResponse(res.status, problem, res.headers, retryAfter == null ? null : retryAfter / 1000);
      } catch (e) {
        if (e instanceof PrivatizeError) throw e;
        if (signal?.aborted) throw e; // the caller cancelled: don't retry
        const timedOut = ctrl.signal.aborted;
        if (canRetry) { await sleep(this._backoff(attempt)); continue; }
        throw new APIConnectionError({ code: timedOut ? "timeout" : "connection_error",
          title: timedOut ? "The request timed out." : "Couldn't reach the Privatize API.",
          detail: timedOut ? `No answer within ${(timeout ?? this.timeout) / 1000} seconds.` : String(e?.message ?? e), cause: e });
      } finally {
        clearTimeout(timer);
        signal?.removeEventListener?.("abort", onAbort);
      }
    }
  }

  _backoff(attempt) {
    const base = Math.min(this.maxRetryDelay, this.initialRetryDelay * 2 ** attempt);
    return base * (0.5 + Math.random() * 0.5); // jitter, so many clients don't retry in step
  }
}

function localError(code, title, param) { return new InvalidRequestError({ code, title, param }); }

function retryAfterMs(headers, problem) {
  const h = headers.get("retry-after");
  if (h) {
    const s = Number(h);
    if (Number.isFinite(s)) return Math.max(0, s * 1000);
    const t = Date.parse(h);
    if (!Number.isNaN(t)) return Math.max(0, t - Date.now());
  }
  if (problem && typeof problem.retry_after === "number") return Math.max(0, problem.retry_after * 1000);
  return null;
}

function num(v) { if (v === null || v === undefined || v === "") return null; const n = Number(v); return Number.isFinite(n) ? n : null; }

function responseInfo(res) {
  const rl = { limit: num(res.headers.get("ratelimit-limit")), remaining: num(res.headers.get("ratelimit-remaining")), reset: num(res.headers.get("ratelimit-reset")) };
  return { status: res.status, requestId: res.headers.get("privatize-request-id"), rateLimit: rl.limit === null && rl.remaining === null && rl.reset === null ? null : rl,
           headers: Object.fromEntries(res.headers.entries()) };
}

/** Adds requestId, rateLimit and lastResponse as non-enumerable properties, so JSON.stringify shows only the data. */
function attach(obj, info) {
  if (obj && typeof obj === "object") {
    Object.defineProperties(obj, {
      requestId: { value: info?.requestId ?? null, enumerable: false, configurable: true },
      rateLimit: { value: info?.rateLimit ?? null, enumerable: false, configurable: true },
      lastResponse: { value: info ?? null, enumerable: false, configurable: true },
    });
  }
  return obj;
}

export {
  PrivatizeError, InvalidRequestError, AuthenticationError, InsufficientCreditError, PermissionDeniedError,
  NotFoundError, ConflictError, RateLimitError, APIError, APIConnectionError, DEFAULT_BASE_URL, DOCS_URL,
};
export default Privatize;
