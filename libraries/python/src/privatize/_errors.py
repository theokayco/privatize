"""Errors from the Privatize API, built from RFC 9457 problem details (application/problem+json).

MIT License. Copyright 2026 The Okay Company.
"""

from __future__ import annotations

from typing import Any, Mapping, Optional

RATE_LIMIT_CODES = frozenset({"rate_limited", "test_limit", "fair_use"})
CREDIT_CODES = frozenset({"insufficient_credit", "spend_cap_reached"})
KEY_CODES = frozenset({"invalid_key", "missing_key"})


class PrivatizeError(Exception):
    """Every error this library raises is a PrivatizeError (or one of its subclasses below)."""

    def __init__(
        self,
        code: str,
        title: str,
        *,
        status: Optional[int] = None,
        detail: Optional[str] = None,
        request_id: Optional[str] = None,
        type: Optional[str] = None,
        param: Optional[str] = None,
        retry_after: Optional[float] = None,
        headers: Optional[Mapping[str, str]] = None,
        raw: Any = None,
    ) -> None:
        #: HTTP status, or None when no answer came back (network, timeout) or the library caught it before sending.
        self.status = status
        #: Stable machine-readable code, e.g. "invalid_key", "rate_limited".
        self.code = code
        self.title = title
        self.detail = detail
        #: Privatize-Request-Id: quote it when you write to us.
        self.request_id = request_id
        self.type = type
        #: Link to this error's documentation (the problem's ``type``).
        self.doc_url = type
        self.param = param
        #: Seconds the API asked you to wait, if it said.
        self.retry_after = retry_after
        self.headers = dict(headers) if headers else None
        self.raw = raw
        tail = ", ".join(x for x in (code, request_id and f"request {request_id}") if x)
        message = " ".join(x for x in (title, detail) if x)
        super().__init__(message + (f" [{tail}]" if tail else ""))

    @property
    def is_rate_limited(self) -> bool:
        """Too many requests (also the daily test-key and CLI fair-use limits). Wait ``retry_after`` seconds."""
        return self.status == 429 or self.code in RATE_LIMIT_CODES

    @property
    def is_insufficient_credit(self) -> bool:
        """The free allowance is used up and there's no credit left, or the account's spend cap was reached."""
        return self.code in CREDIT_CODES

    @property
    def is_invalid_key(self) -> bool:
        """The key is missing, unknown, mistyped or revoked."""
        return self.code in KEY_CODES

    @staticmethod
    def from_response(
        status: int, body: Any, headers: Optional[Mapping[str, str]] = None, retry_after: Optional[float] = None
    ) -> "PrivatizeError":
        """Builds the right subclass from a problem+json body (or whatever came back)."""
        p = body if isinstance(body, dict) else {}
        h = {k.lower(): v for k, v in (headers or {}).items()}

        def s(key: str) -> Optional[str]:
            v = p.get(key)
            return v if isinstance(v, str) else None

        cls: type[PrivatizeError]
        if status in (400, 413):
            cls = InvalidRequestError
        elif status == 401:
            cls = AuthenticationError
        elif status == 402:
            cls = InsufficientCreditError
        elif status == 403:
            cls = PermissionDeniedError
        elif status == 404:
            cls = NotFoundError
        elif status == 409:
            cls = ConflictError
        elif status == 429:
            cls = RateLimitError
        elif status >= 500:
            cls = APIError
        else:
            cls = PrivatizeError
        return cls(
            s("code") or f"http_{status}",
            s("title") or f"The API answered with HTTP {status}.",
            status=status,
            detail=s("detail"),
            request_id=s("request_id") or h.get("privatize-request-id"),
            type=s("type"),
            param=s("param"),
            retry_after=retry_after,
            headers=h or None,
            raw=body,
        )


class InvalidRequestError(PrivatizeError):
    """400 or 413: the request itself needs fixing (also raised locally, before sending, with status None)."""


class AuthenticationError(PrivatizeError):
    """401: missing, unknown or revoked key."""


class InsufficientCreditError(PrivatizeError):
    """402: free allowance used and no credit, or spend cap reached."""


class PermissionDeniedError(PrivatizeError):
    """403: this key can't be used here (demo key on a paid endpoint, secret key in a browser, wrong site)."""


class NotFoundError(PrivatizeError):
    """404: no such company or endpoint."""


class ConflictError(PrivatizeError):
    """409: an Idempotency-Key was reused with a different body."""


class RateLimitError(PrivatizeError):
    """429: too many requests. Retried for you; raised once retries run out."""


class APIError(PrivatizeError):
    """5xx: something went wrong on our side. Retried for you."""


class APIConnectionError(PrivatizeError):
    """No answer: the network failed or the request timed out. Retried for you."""
