"""The Privatize API client. Name the companies your house talks to.

Standard library only (urllib, json, hashlib). MIT License. Copyright 2026 The Okay Company.
"""

from __future__ import annotations

import email.utils
import http.client
import json
import os
import random
import socket
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from typing import Any, Dict, Iterator, List, Mapping, Optional, cast

from ._errors import APIConnectionError, AuthenticationError, InvalidRequestError, PrivatizeError
from ._hosts import DEFAULT_BASE_URL, DOCS_URL
from ._lookup import link_candidates, sha256hex
from ._types import (
    Company, CompanySummary, Domain, DomainList, LinkCheck, PrivatizeObject, RateLimit, ResponseInfo, Role,
)
from ._version import VERSION

MAX_BATCH = 1000
RETRY_STATUS = frozenset({429, 500, 502, 503, 504})
NOTE_LISTED = "On a public scam, phishing or malware list. Lists can be wrong."
NOTE_NOT_LISTED = "Not on our lists. That doesn't prove it's safe."


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args: Any, **kwargs: Any) -> None:  # the API never redirects; don't follow with the key
        return None


class Privatize:
    """A client for the Privatize API.

    >>> client = Privatize("pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01")
    >>> client.lookup_domain("graph.facebook.com").company.name
    'Meta'
    """

    def __init__(
        self,
        api_key: Optional[str] = None,
        *,
        base_url: Optional[str] = None,
        timeout: float = 30.0,
        max_retries: int = 2,
        initial_retry_delay: float = 0.5,
        max_retry_delay: float = 8.0,
        max_retry_after: float = 60.0,
    ) -> None:
        """``api_key`` defaults to PRIVATIZE_API_KEY; ``base_url`` to PRIVATIZE_API_BASE, then the production API.
        ``timeout`` is seconds per attempt. ``max_retries`` retries follow the first try on 429, 500, 502, 503, 504
        and network errors."""
        key = api_key or os.environ.get("PRIVATIZE_API_KEY")
        if not key:
            raise AuthenticationError(
                "missing_key", "No API key.",
                detail=f'Pass one to Privatize("pvz_...") or set PRIVATIZE_API_KEY. Get a free key, or try the demo key, at {DOCS_URL}.',
            )
        self._api_key = key
        self.base_url = (base_url or os.environ.get("PRIVATIZE_API_BASE") or DEFAULT_BASE_URL).rstrip("/")
        self.timeout = timeout
        self.max_retries = max_retries
        self.initial_retry_delay = initial_retry_delay
        self.max_retry_delay = max_retry_delay
        self.max_retry_after = max_retry_after
        self._opener = urllib.request.build_opener(_NoRedirect)

    def __repr__(self) -> str:
        return f"Privatize(base_url={self.base_url!r}, test_mode={self.test_mode})"

    @property
    def test_mode(self) -> bool:
        """True for pvz_test_ keys: fixed fixture answers, never billed."""
        return self._api_key.startswith("pvz_test_")

    # --- Lookups ---------------------------------------------------------------------------------------------------

    def lookup_domain(self, host: str) -> Domain:
        """Which company is behind an address, and which lists name it."""
        if not isinstance(host, str) or not host.strip():
            raise InvalidRequestError("invalid_host", "That isn't a domain or hostname.", param="host")
        return cast(Domain, self._request("GET", "/v1/domain/" + urllib.parse.quote(host.strip(), safe="")))

    def lookup_domains(self, hosts: List[str], *, idempotency_key: Optional[str] = None) -> DomainList:
        """Up to 1,000 addresses in one request. Safe to retry: an Idempotency-Key is sent (and reused on retries)."""
        hosts = list(hosts)
        if not hosts:
            raise InvalidRequestError("missing_domains", "Send at least one domain.", param="domains")
        if len(hosts) > MAX_BATCH:
            raise InvalidRequestError("too_many_domains", f"At most {MAX_BATCH} domains a request.", param="domains")
        return cast(DomainList, self._request("POST", "/v1/domains", body={"domains": hosts}, idempotency_key=idempotency_key or str(uuid.uuid4())))

    # --- Link checks -----------------------------------------------------------------------------------------------

    def check_link(self, url: str) -> LinkCheck:
        """Checks a link against public scam, phishing and malware lists. We see the link; for privacy use
        check_link_privately."""
        if not isinstance(url, str) or not url.strip():
            raise InvalidRequestError("missing_url", "Add the link to check.", param="url")
        return cast(LinkCheck, self._request("GET", "/v1/check", query={"url": url}))

    def check_link_privately(self, url: str) -> LinkCheck:
        """The same answer as check_link, but we can't see what you check. The link's host and each parent domain are
        hashed here (SHA-256); only the first 5 hex characters of a hash are sent, with padding, and the answers are
        compared here."""
        candidates = link_candidates(url)
        if not candidates:
            raise InvalidRequestError("invalid_url", "That isn't a link we can check.", param="url")
        ranges: Dict[str, Any] = {}
        last: Any = None
        match: Optional[Dict[str, Any]] = None
        for name in candidates:
            h = sha256hex(name)
            prefix = h[:5]
            if prefix not in ranges:
                last = self._request("GET", f"/v1/check/range/{prefix}", headers={"Privatize-Padding": "true"})
                ranges[prefix] = last
            for m in ranges[prefix].get("matches") or []:
                if m.get("suffix") == h[5:] and m.get("lists"):
                    match = {"name": name, "match": "exact" if name == candidates[0] else "domain", "lists": list(m["lists"])}
                    break
            if match:
                break
        out = {
            "object": "link_check", "host": candidates[0], "verdict": "listed" if match else "not_listed", "match": match,
            "note": NOTE_LISTED if match else NOTE_NOT_LISTED, "private": True,
            "list_version": last.get("list_version"), "updated_at": last.get("updated_at"), "sources": last.get("sources"),
        }
        return cast(LinkCheck, PrivatizeObject.wrap(out, last.last_response))

    # --- Companies -------------------------------------------------------------------------------------------------

    def get_company(self, id: str) -> Company:
        """A company's profile: what it does, what it typically collects, its domains and SDKs."""
        if not isinstance(id, str) or not id:
            raise InvalidRequestError("invalid_id", 'Pass a company id, like "meta".', param="id")
        return cast(Company, self._request("GET", "/v1/company/" + urllib.parse.quote(id, safe="")))

    def list_companies(
        self, *, q: Optional[str] = None, role: Optional[Role] = None, limit: Optional[int] = None, starting_after: Optional[str] = None
    ) -> "CompanyPage":
        """One page of companies. ``.auto_paging_iter()`` on the page walks every company, page after page."""
        params = {"q": q, "role": role, "limit": limit}
        page = self._request("GET", "/v1/companies", query={**params, "starting_after": starting_after})
        return CompanyPage(self, params, page)

    def iter_companies(self, *, q: Optional[str] = None, role: Optional[Role] = None, limit: Optional[int] = None) -> Iterator[CompanySummary]:
        """Every company that matches, fetching pages as needed."""
        return self.list_companies(q=q, role=role, limit=limit).auto_paging_iter()

    # --- Reference data --------------------------------------------------------------------------------------------

    def sdks(self) -> Dict[str, Any]:
        """Tracking SDKs by package name per ecosystem, with hints for Apple's privacy label and Google's Data safety form."""
        return cast(Dict[str, Any], self._request("GET", "/v1/sdks"))

    def lists_version(self) -> Dict[str, Any]:
        """The versions of the weekly lists, the company map and the hourly link feed."""
        return cast(Dict[str, Any], self._request("GET", "/v1/lists/version"))

    def download_snapshot(self) -> bytes:
        """The offline snapshot as gzip bytes (see privatize.offline to answer lookups locally)."""
        return cast(bytes, self._request("GET", "/v1/snapshot", raw=True))

    # --- Transport -------------------------------------------------------------------------------------------------

    def _request(
        self,
        method: str,
        path: str,
        *,
        query: Optional[Mapping[str, Any]] = None,
        body: Any = None,
        headers: Optional[Mapping[str, str]] = None,
        idempotency_key: Optional[str] = None,
        raw: bool = False,
    ) -> Any:
        url = self.base_url + path
        if query:
            q = {k: str(v) for k, v in query.items() if v is not None and v != ""}
            if q:
                url += "?" + urllib.parse.urlencode(q)
        h = {
            "Authorization": f"Bearer {self._api_key}",
            "Accept": "application/gzip" if raw else "application/json",
            "User-Agent": f"privatize-python/{VERSION}",
            **(headers or {}),
        }
        data = None
        if body is not None:
            data = json.dumps(body).encode("utf-8")
            h["Content-Type"] = "application/json"
        if idempotency_key:
            h["Idempotency-Key"] = idempotency_key  # the same key on every retry

        attempt = 0
        while True:
            can_retry = attempt < self.max_retries
            req = urllib.request.Request(url, data=data, headers=h, method=method)
            try:
                with self._opener.open(req, timeout=self.timeout) as res:
                    payload = res.read()
                    if raw:
                        return payload
                    info = _response_info(res.status, res.headers)
                    return PrivatizeObject.wrap(json.loads(payload.decode("utf-8")), info)
            except urllib.error.HTTPError as e:
                status = e.code
                resp_headers = {k.lower(): v for k, v in e.headers.items()} if e.headers else {}
                try:
                    problem = json.loads(e.read().decode("utf-8"))
                except (ValueError, OSError):
                    problem = None
                finally:
                    e.close()
                retry_after = _retry_after(resp_headers, problem)
                if status in RETRY_STATUS and can_retry and (retry_after or 0) <= self.max_retry_after:
                    time.sleep(retry_after if retry_after is not None else self._backoff(attempt))
                    attempt += 1
                    continue
                raise PrivatizeError.from_response(status, problem, resp_headers, retry_after) from None
            except (urllib.error.URLError, OSError, http.client.HTTPException) as e:
                reason = getattr(e, "reason", e)
                timed_out = isinstance(reason, (socket.timeout, TimeoutError))
                if can_retry:
                    time.sleep(self._backoff(attempt))
                    attempt += 1
                    continue
                raise APIConnectionError(
                    "timeout" if timed_out else "connection_error",
                    "The request timed out." if timed_out else "Couldn't reach the Privatize API.",
                    detail=f"No answer within {self.timeout:g} seconds." if timed_out else str(reason),
                ) from e

    def _backoff(self, attempt: int) -> float:
        base = min(self.max_retry_delay, self.initial_retry_delay * (2**attempt))
        return base * (0.5 + random.random() * 0.5)  # jitter, so many clients don't retry in step


class CompanyPage(PrivatizeObject):
    """A page of companies (``data``, ``has_more`` and the stamp), with ``auto_paging_iter()``."""

    def __init__(self, client: Privatize, params: Dict[str, Any], page: PrivatizeObject) -> None:
        super().__init__(page)
        object.__setattr__(self, "_client", client)
        object.__setattr__(self, "_params", params)
        object.__setattr__(self, "last_response", page.last_response)
        object.__setattr__(self, "request_id", page.request_id)
        object.__setattr__(self, "rate_limit", page.rate_limit)

    def auto_paging_iter(self) -> Iterator[CompanySummary]:
        page: Any = self
        while True:
            yield from page["data"]
            if not page.get("has_more") or not page["data"]:
                return
            page = self._client._request("GET", "/v1/companies", query={**self._params, "starting_after": page["data"][-1]["id"]})


def _num(v: Optional[str]) -> Optional[int]:
    if v is None or v == "":
        return None
    try:
        return int(float(v))
    except ValueError:
        return None


def _response_info(status: int, headers: Any) -> ResponseInfo:
    h = {k.lower(): v for k, v in headers.items()}
    rl = RateLimit(_num(h.get("ratelimit-limit")), _num(h.get("ratelimit-remaining")), _num(h.get("ratelimit-reset")))
    has_rl = any(x is not None for x in (rl.limit, rl.remaining, rl.reset))
    return ResponseInfo(status=status, request_id=h.get("privatize-request-id"), rate_limit=rl if has_rl else None, headers=h)


def _retry_after(headers: Mapping[str, str], problem: Any) -> Optional[float]:
    v = headers.get("retry-after")
    if v:
        try:
            return max(0.0, float(v))
        except ValueError:
            try:
                when = email.utils.parsedate_to_datetime(v)
                return max(0.0, when.timestamp() - time.time())
            except (TypeError, ValueError):
                pass
    if isinstance(problem, dict) and isinstance(problem.get("retry_after"), (int, float)):
        return max(0.0, float(problem["retry_after"]))
    return None

