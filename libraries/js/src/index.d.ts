// Types for @privatize/api. They follow openapi/openapi.json (components.schemas).
// MIT License. Copyright 2026 The Okay Company.

export declare const VERSION: string;
export declare const MAX_BATCH: 1000;
export declare const DEFAULT_BASE_URL: string;
export declare const DOCS_URL: string;

export type Role =
  | "social" | "ads" | "exchange" | "broker" | "location" | "attribution" | "analytics" | "replay" | "messaging"
  | "measurement" | "crash" | "apple" | "applelocation" | "scam" | "service" | "other";

export type Risk = "high" | "medium" | "low" | null;

export interface Source { name: string; url?: string; license?: string; used_for?: string[]; list?: string; }

/** Rate-limit headers of the response (RateLimit-Limit / -Remaining / -Reset, reset in seconds). */
export interface RateLimit { limit: number | null; remaining: number | null; reset: number | null; }

export interface ResponseInfo { status: number; requestId: string | null; rateLimit: RateLimit | null; headers: Record<string, string>; }

/** Every data answer says which lists answered it. */
export interface Stamped { list_version: string; updated_at: string; sources: Source[]; }

/** Non-enumerable extras on every answer (they don't show up in JSON.stringify). */
export interface WithResponse {
  /** Privatize-Request-Id: quote it when you write to us. */
  readonly requestId: string | null;
  readonly rateLimit: RateLimit | null;
  readonly lastResponse: ResponseInfo | null;
}

export interface CompanySummary {
  id: string | null;
  name: string;
  parent: string | null;
  role: Role;
  role_label: string;
  /** Privatize's rating of this kind of service, not a finding about the company. */
  risk: Risk;
  rated: boolean;
  url?: string;
}

export interface Domain extends Stamped {
  object: "domain";
  host: string;
  data_collector: boolean;
  kind: "data_collector" | "scam" | "adult" | "gambling" | "service" | "unlisted" | "protected";
  lists: Array<"data_collectors" | "scam" | "adult" | "gambling">;
  match: { list: string; name: string; match: "exact" | "domain" } | null;
  company: CompanySummary | null;
  company_match?: { name: string; match: "exact" | "domain" };
}

export interface DomainError { host: string; error: "invalid_host"; }

export interface DomainList extends Stamped {
  object: "list";
  count: number;
  /** How many lookups this request was charged (0 on an idempotent replay). */
  counted: number;
  data: Array<Omit<Domain, "object" | keyof Stamped> | DomainError>;
}

export interface Company extends Stamped {
  object: "company";
  id: string;
  name: string;
  parent: string | null;
  data_collector: boolean;
  role: Role;
  role_label: string;
  risk: Risk;
  rated?: boolean;
  does: string;
  typically_collects: string[];
  domains: string[];
  sdks: string[];
}

export interface CompanyList extends Stamped {
  object: "list";
  data: CompanySummary[];
  has_more: boolean;
}

export interface LinkCheck extends Stamped {
  object: "link_check";
  host: string;
  verdict: "listed" | "not_listed";
  match: { name: string; match: "exact" | "domain"; lists: string[] } | null;
  note: string;
  /** true when the answer came from checkLinkPrivately. */
  private?: boolean;
}

export interface HashRange extends Stamped {
  object: "hash_range";
  prefix: string;
  hash: "sha256";
  padded: boolean;
  count: number;
  /** suffix: the other 59 hex characters. lists: empty for padding. */
  matches: Array<{ suffix: string; lists: string[] }>;
}

/** RFC 9457 problem details, as the API sends them. */
export interface Problem { type: string; title: string; status: number; code: string; detail?: string; request_id?: string; param?: string; retry_after?: number; }

export interface ListsVersion {
  list_version: string;
  map_version: string;
  updated_at: string;
  sources: Source[];
  link_feed: { version: string; updated_at: string };
  snapshot: string;
}

export interface SdkEntry { id: string; company: string; name: string; [ecosystem: string]: string | string[]; }
export interface Sdks extends Stamped {
  map_version: string;
  license: string;
  hints_by_role: Record<string, { apple?: Record<string, unknown>; google?: Record<string, unknown> }>;
  sdks: SdkEntry[];
}

export interface ClientOptions {
  /** Defaults to PRIVATIZE_API_KEY. */
  apiKey?: string;
  /** Defaults to PRIVATIZE_API_BASE, then the production API. */
  baseUrl?: string;
  /** Milliseconds per attempt. Default 30000. */
  timeout?: number;
  /** Retries after the first try on 429, 500, 502, 503, 504 and network errors. Default 2. */
  maxRetries?: number;
  /** First backoff in milliseconds (doubles each retry, with jitter). Default 500. */
  initialRetryDelay?: number;
  /** Longest backoff in milliseconds. Default 8000. */
  maxRetryDelay?: number;
  /** Longest Retry-After the client will wait out before giving up. Default 60000. */
  maxRetryAfter?: number;
  /** A fetch to use instead of globalThis.fetch. */
  fetch?: typeof fetch;
}

export interface RequestOptions { signal?: AbortSignal; timeout?: number; headers?: Record<string, string>; }

export interface ListCompaniesParams { q?: string; role?: Role; limit?: number; startingAfter?: string; }

/** Await it for one page, or iterate it with `for await` for every company. */
export interface CompanyPagePromise extends Promise<CompanyList & WithResponse>, AsyncIterable<CompanySummary> {
  autoPagingToArray(options?: { limit?: number }): Promise<CompanySummary[]>;
}

export declare class Privatize {
  constructor(apiKey?: string, options?: Omit<ClientOptions, "apiKey">);
  constructor(options: ClientOptions);
  readonly baseUrl: string;
  readonly testMode: boolean;
  lookupDomain(host: string, options?: RequestOptions): Promise<Domain & WithResponse>;
  lookupDomains(hosts: string[], options?: RequestOptions & { idempotencyKey?: string }): Promise<DomainList & WithResponse>;
  checkLink(url: string, options?: RequestOptions): Promise<LinkCheck & WithResponse>;
  checkLinkPrivately(url: string, options?: RequestOptions): Promise<LinkCheck & WithResponse>;
  getCompany(id: string, options?: RequestOptions): Promise<Company & WithResponse>;
  listCompanies(params?: ListCompaniesParams, options?: RequestOptions): CompanyPagePromise;
  sdks(options?: RequestOptions): Promise<Sdks & WithResponse>;
  listsVersion(options?: RequestOptions): Promise<ListsVersion & WithResponse>;
  downloadSnapshot(options?: RequestOptions): Promise<Uint8Array>;
}
export default Privatize;

export interface PrivatizeErrorInit {
  status?: number | null; code: string; title: string; detail?: string | null; requestId?: string | null; type?: string | null;
  param?: string | null; retryAfter?: number | null; headers?: Record<string, string> | null; raw?: unknown; cause?: unknown;
}

export declare class PrivatizeError extends Error {
  constructor(init: PrivatizeErrorInit);
  /** HTTP status, or null when no answer came back (network, timeout) or the library caught it before sending. */
  readonly status: number | null;
  readonly code: string;
  readonly title: string;
  readonly detail: string | null;
  readonly requestId: string | null;
  /** The problem's `type`: a link to this error's documentation. */
  readonly docUrl: string | null;
  readonly type: string | null;
  readonly param: string | null;
  /** Seconds the API asked you to wait, if it said. */
  readonly retryAfter: number | null;
  readonly headers: Record<string, string> | null;
  readonly raw: unknown;
  readonly isRateLimited: boolean;
  readonly isInsufficientCredit: boolean;
  readonly isInvalidKey: boolean;
  static fromResponse(status: number, body: unknown, headers?: Headers, retryAfter?: number | null): PrivatizeError;
}
export declare class InvalidRequestError extends PrivatizeError {}
export declare class AuthenticationError extends PrivatizeError {}
export declare class InsufficientCreditError extends PrivatizeError {}
export declare class PermissionDeniedError extends PrivatizeError {}
export declare class NotFoundError extends PrivatizeError {}
export declare class ConflictError extends PrivatizeError {}
export declare class RateLimitError extends PrivatizeError {}
export declare class APIError extends PrivatizeError {}
export declare class APIConnectionError extends PrivatizeError {}
