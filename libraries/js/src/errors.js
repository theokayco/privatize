// Errors from the Privatize API, built from RFC 9457 problem details (application/problem+json).
// MIT License. Copyright 2026 The Okay Company.

const RATE_LIMIT_CODES = new Set(["rate_limited", "test_limit", "fair_use"]);
const CREDIT_CODES = new Set(["insufficient_credit", "spend_cap_reached"]);
const KEY_CODES = new Set(["invalid_key", "missing_key"]);

/** Every error this library throws is a PrivatizeError (or one of its subclasses below). */
export class PrivatizeError extends Error {
  /**
   * @param {object} p
   * @param {number|null} [p.status] HTTP status, or null when no answer came back (network, timeout, local checks).
   * @param {string} p.code Stable machine-readable code, e.g. "invalid_key", "rate_limited".
   * @param {string} p.title One plain sentence.
   * @param {string|null} [p.detail] What to do about it.
   * @param {string|null} [p.requestId] Privatize-Request-Id: quote it when you write to us.
   * @param {string|null} [p.type] Link to the error's documentation.
   */
  constructor({ status = null, code, title, detail = null, requestId = null, type = null, param = null, retryAfter = null, headers = null, raw = null, cause } = {}) {
    const tail = [code, requestId && `request ${requestId}`].filter(Boolean).join(", ");
    super([title, detail].filter(Boolean).join(" ") + (tail ? ` [${tail}]` : ""), cause ? { cause } : undefined);
    this.name = new.target.name;
    this.status = status;
    this.code = code;
    this.title = title;
    this.detail = detail;
    this.requestId = requestId;
    this.type = type;
    this.docUrl = type;
    this.param = param;
    this.retryAfter = retryAfter;
    this.headers = headers;
    this.raw = raw;
  }

  /** Too many requests (also the daily test-key and CLI fair-use limits). Wait `retryAfter` seconds. */
  get isRateLimited() { return this.status === 429 || RATE_LIMIT_CODES.has(this.code); }
  /** The free allowance is used up and there's no credit left, or the account's spend cap was reached. */
  get isInsufficientCredit() { return CREDIT_CODES.has(this.code); }
  /** The key is missing, unknown, mistyped or revoked. */
  get isInvalidKey() { return KEY_CODES.has(this.code); }

  /** Builds the right subclass from a problem+json body (or whatever came back). */
  static fromResponse(status, body, headers, retryAfter = null) {
    const p = body && typeof body === "object" ? body : {};
    const requestId = p.request_id ?? headers?.get?.("privatize-request-id") ?? null;
    const init = {
      status,
      code: typeof p.code === "string" ? p.code : `http_${status}`,
      title: typeof p.title === "string" ? p.title : `The API answered with HTTP ${status}.`,
      detail: typeof p.detail === "string" ? p.detail : null,
      requestId,
      type: typeof p.type === "string" ? p.type : null,
      param: typeof p.param === "string" ? p.param : null,
      retryAfter,
      headers: headers ? Object.fromEntries(headers.entries()) : null,
      raw: body ?? null,
    };
    const Cls = status === 400 || status === 413 ? InvalidRequestError
      : status === 401 ? AuthenticationError
      : status === 402 ? InsufficientCreditError
      : status === 403 ? PermissionDeniedError
      : status === 404 ? NotFoundError
      : status === 409 ? ConflictError
      : status === 429 ? RateLimitError
      : status >= 500 ? APIError
      : PrivatizeError;
    return new Cls(init);
  }
}

/** 400 or 413: the request itself needs fixing (also thrown locally, before sending, with status null). */
export class InvalidRequestError extends PrivatizeError {}
/** 401: missing, unknown or revoked key. */
export class AuthenticationError extends PrivatizeError {}
/** 402: free allowance used and no credit, or spend cap reached. */
export class InsufficientCreditError extends PrivatizeError {}
/** 403: this key can't be used here (demo key on a paid endpoint, secret key in a browser, wrong site). */
export class PermissionDeniedError extends PrivatizeError {}
/** 404: no such company or endpoint. */
export class NotFoundError extends PrivatizeError {}
/** 409: an Idempotency-Key was reused with a different body. */
export class ConflictError extends PrivatizeError {}
/** 429: too many requests. Retried for you; this is thrown once retries run out. */
export class RateLimitError extends PrivatizeError {}
/** 5xx: something went wrong on our side. Retried for you. */
export class APIError extends PrivatizeError {}
/** No answer: the network failed or the request timed out. Retried for you. */
export class APIConnectionError extends PrivatizeError {}
