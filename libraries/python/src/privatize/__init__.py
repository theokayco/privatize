"""Privatize API client for Python. Name the companies your house talks to.

    from privatize import Privatize
    client = Privatize("pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01")
    print(client.lookup_domain("graph.facebook.com").company.name)   # Meta

MIT License. Copyright 2026 The Okay Company. No dependencies.
"""

from ._client import MAX_BATCH, CompanyPage, Privatize
from ._errors import (
    APIConnectionError,
    APIError,
    AuthenticationError,
    ConflictError,
    InsufficientCreditError,
    InvalidRequestError,
    NotFoundError,
    PermissionDeniedError,
    PrivatizeError,
    RateLimitError,
)
from ._hosts import DEFAULT_BASE_URL, DOCS_URL
from ._types import (
    Company,
    CompanyList,
    CompanySummary,
    Domain,
    DomainList,
    HashRange,
    LinkCheck,
    PrivatizeObject,
    Problem,
    RateLimit,
    ResponseInfo,
    Source,
)
from ._version import VERSION

__version__ = VERSION
__all__ = [
    "Privatize", "CompanyPage", "MAX_BATCH", "VERSION", "DEFAULT_BASE_URL", "DOCS_URL",
    "PrivatizeError", "InvalidRequestError", "AuthenticationError", "InsufficientCreditError", "PermissionDeniedError",
    "NotFoundError", "ConflictError", "RateLimitError", "APIError", "APIConnectionError",
    "Domain", "DomainList", "Company", "CompanyList", "CompanySummary", "LinkCheck", "HashRange", "Problem", "Source",
    "RateLimit", "ResponseInfo", "PrivatizeObject",
]
