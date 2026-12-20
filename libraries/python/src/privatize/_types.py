"""Answer types. They follow openapi/openapi.json (components.schemas).

Every answer is a ``PrivatizeObject``: a dict (so ``r["company"]["name"]`` works and it prints as JSON) that also
allows attribute access (``r.company.name``) and carries ``request_id`` and ``rate_limit`` from the response headers.
The TypedDicts below describe the keys for editors and type checkers.

MIT License. Copyright 2026 The Okay Company.
"""

from __future__ import annotations

from dataclasses import dataclass, field
from typing import Any, Dict, List, Literal, Optional, TypedDict

Role = Literal[
    "social", "ads", "exchange", "broker", "location", "attribution", "analytics", "replay", "messaging",
    "measurement", "crash", "apple", "applelocation", "scam", "service", "other",
]
Kind = Literal["data_collector", "scam", "adult", "gambling", "service", "unlisted", "protected"]


@dataclass(frozen=True)
class RateLimit:
    """RateLimit-Limit / -Remaining / -Reset (seconds until the window resets)."""

    limit: Optional[int]
    remaining: Optional[int]
    reset: Optional[int]


@dataclass(frozen=True)
class ResponseInfo:
    status: int
    request_id: Optional[str]
    rate_limit: Optional[RateLimit]
    headers: Dict[str, str] = field(default_factory=dict)


class PrivatizeObject(Dict[str, Any]):
    """A dict with attribute access, plus the response's request id and rate limits."""

    request_id: Optional[str]
    rate_limit: Optional[RateLimit]
    last_response: Optional[ResponseInfo]

    def __init__(self, *args: Any, **kwargs: Any) -> None:
        super().__init__(*args, **kwargs)
        object.__setattr__(self, "request_id", None)
        object.__setattr__(self, "rate_limit", None)
        object.__setattr__(self, "last_response", None)

    def __getattr__(self, name: str) -> Any:
        try:
            return self[name]
        except KeyError:
            raise AttributeError(name) from None

    def __setattr__(self, name: str, value: Any) -> None:
        if name in ("request_id", "rate_limit", "last_response"):
            object.__setattr__(self, name, value)
        else:
            self[name] = value

    def __reduce__(self) -> Any:  # pickles as a plain dict
        return (dict, (dict(self),))

    @staticmethod
    def wrap(value: Any, info: Optional[ResponseInfo] = None) -> Any:
        """Turns nested dicts into PrivatizeObjects; attaches ``info`` to the top one."""
        if isinstance(value, dict):
            obj = PrivatizeObject({k: PrivatizeObject.wrap(v) for k, v in value.items()})
            if info is not None:
                object.__setattr__(obj, "last_response", info)
                object.__setattr__(obj, "request_id", info.request_id)
                object.__setattr__(obj, "rate_limit", info.rate_limit)
            return obj
        if isinstance(value, list):
            return [PrivatizeObject.wrap(v) for v in value]
        return value


class Source(TypedDict, total=False):
    name: str
    url: str
    license: str
    used_for: List[str]
    list: str


class Stamped(TypedDict):
    list_version: str
    updated_at: str
    sources: List[Source]


class CompanySummary(TypedDict, total=False):
    id: Optional[str]
    name: str
    parent: Optional[str]
    role: Role
    role_label: str
    risk: Optional[Literal["high", "medium", "low"]]  # Privatize's rating of this kind of service, not a finding
    rated: bool
    url: str


class DomainMatch(TypedDict):
    list: str
    name: str
    match: Literal["exact", "domain"]


class Domain(Stamped, total=False):
    object: Literal["domain"]
    host: str
    data_collector: bool
    kind: Kind
    lists: List[Literal["data_collectors", "scam", "adult", "gambling"]]
    match: Optional[DomainMatch]
    company: Optional[CompanySummary]
    company_match: Dict[str, str]


class DomainList(Stamped, total=False):
    object: Literal["list"]
    count: int
    counted: int  # how many lookups this request was charged (0 on an idempotent replay)
    data: List[Dict[str, Any]]  # Domain answers, or {"host": ..., "error": "invalid_host"}


class Company(Stamped, total=False):
    object: Literal["company"]
    id: str
    name: str
    parent: Optional[str]
    data_collector: bool
    role: Role
    role_label: str
    risk: Optional[str]
    rated: bool
    does: str
    typically_collects: List[str]
    domains: List[str]
    sdks: List[str]


class CompanyList(Stamped, total=False):
    object: Literal["list"]
    data: List[CompanySummary]
    has_more: bool


class LinkMatch(TypedDict):
    name: str
    match: Literal["exact", "domain"]
    lists: List[str]


class LinkCheck(Stamped, total=False):
    object: Literal["link_check"]
    host: str
    verdict: Literal["listed", "not_listed"]
    match: Optional[LinkMatch]
    note: str
    private: bool  # True when the answer came from check_link_privately


class HashRangeMatch(TypedDict):
    suffix: str  # the other 59 hex characters
    lists: List[str]  # empty for padding


class HashRange(Stamped, total=False):
    object: Literal["hash_range"]
    prefix: str
    hash: Literal["sha256"]
    padded: bool
    count: int
    matches: List[HashRangeMatch]


class Problem(TypedDict, total=False):
    """RFC 9457 problem details, as the API sends them."""

    type: str
    title: str
    status: int
    code: str
    detail: str
    request_id: str
    param: str
    retry_after: float
