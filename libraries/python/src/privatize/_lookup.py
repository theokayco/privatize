"""A faithful port of lists/lib/lookup.mjs: which company is behind an address, and which lists name it.

It must give the same answers as the API. tests/test_offline.py checks it against answers produced by the reference
JavaScript (libraries/tools/make-parity.mjs).

MIT License. Copyright 2026 The Okay Company.
"""

from __future__ import annotations

import hashlib
import re
import unicodedata
from typing import Any, Callable, Dict, List, Optional, Set, Tuple
from urllib.parse import unquote, urlsplit

LIST = {"collectorExact": 1, "collectorDomain": 2, "scam": 4, "adult": 8, "gambling": 16}
_BITS = {
    "data-collectors-exact": LIST["collectorExact"],
    "data-collectors": LIST["collectorDomain"],
    "scam": LIST["scam"],
    "adult": LIST["adult"],
    "gambling": LIST["gambling"],
}
_HOST_RE = re.compile(r"[a-z0-9_]([a-z0-9_-]{0,62})(\.[a-z0-9_]([a-z0-9_-]{0,62}))*")
_IP_RE = re.compile(r"[0-9]{1,3}(\.[0-9]{1,3}){3}")
_SPECIAL = {"http", "https", "ws", "wss", "ftp", "file"}
_DOTS = str.maketrans({"。": ".", "．": ".", "｡": "."})
_JS_SPACE = " \t\n\v\f\r                 　﻿"


def _utf16_len(s: str) -> int:
    return len(s.encode("utf-16-le")) // 2


def _ipv4_number(part: str) -> Optional[int]:
    if part == "":
        return None
    try:
        if part[:2] in ("0x", "0X"):
            return int(part[2:] or "0", 16)
        if len(part) > 1 and part[0] == "0":
            return int(part[1:], 8)
        return int(part, 10)
    except ValueError:
        return None


def _whatwg_ipv4(host: str) -> Tuple[bool, Optional[str]]:
    """WHATWG's IPv4 parser for special URLs: (looks like IPv4, dotted form or None when invalid)."""
    parts = host.split(".")
    if parts[-1] == "" and len(parts) > 1:
        parts = parts[:-1]
    last = parts[-1]
    if not (re.fullmatch(r"[0-9]+", last) or re.fullmatch(r"0[xX][0-9a-fA-F]*", last)):
        return False, None
    if len(parts) > 4:
        return True, None
    nums = [_ipv4_number(p) for p in parts]
    if any(n is None for n in nums):
        return True, None
    ns = [n for n in nums if n is not None]
    if any(n > 255 for n in ns[:-1]) or ns[-1] >= 256 ** (5 - len(ns)):
        return True, None
    value = ns[-1]
    for i, n in enumerate(ns[:-1]):
        value += n * 256 ** (3 - i)
    return True, ".".join(str((value >> s) & 255) for s in (24, 16, 8, 0))


def _to_ascii(s: str) -> Optional[str]:
    """Internationalised names to their punycode form, as the URL parser does (UTS 46, closely approximated)."""
    s = unicodedata.normalize("NFKC", s.translate(_DOTS)).lower()
    out = []
    for label in s.split("."):
        if label.isascii():
            out.append(label)
        else:
            try:
                out.append("xn--" + label.encode("punycode").decode("ascii"))
            except UnicodeError:
                return None
    return ".".join(out)


def _url_hostname(s: str) -> Optional[str]:
    """Approximates ``new URL(s).hostname``; None where the URL parser would throw."""
    try:
        parts = urlsplit(s)
        parts.port  # raises ValueError for a bad port, as the URL parser does
    except ValueError:
        return None
    if not parts.scheme or not re.fullmatch(r"[a-z][a-z0-9+.-]*", parts.scheme):
        return None
    host = parts.hostname
    if not host:
        return None
    if parts.scheme in _SPECIAL:
        host = unquote(host)
        if not host.isascii():
            host = _to_ascii(host) or ""
        looks, v4 = _whatwg_ipv4(host)
        if looks:
            return v4
    elif not host.isascii():  # opaque hosts are percent-encoded by the URL parser, so never a valid hostname
        return None
    if ":" in host:  # IPv6 literal: the URL parser keeps the brackets
        return "[" + host + "]"
    return host


def normalize_host(value: Any) -> Optional[str]:
    """Lower-cases, strips a trailing dot, a port, a scheme and a path; None for anything that isn't a hostname."""
    if not isinstance(value, str):
        return None
    s = value.strip(_JS_SPACE).lower()
    if not s:
        return None
    if "://" in s:
        h = _url_hostname(s)
        if h is None:
            return None
        s = h
    else:
        s = s.split("/")[0].split("?")[0].split("#")[0]
        if "@" in s:
            s = s[s.rfind("@") + 1 :]
        if re.match(r"\[[^\n]*\]", s):  # IPv6 literal
            return None
        s = re.sub(r":[0-9]+\Z", "", s)
    if s.endswith("."):
        s = s[:-1]
    if s.startswith("*."):
        s = s[2:]
    if _utf16_len(s) < 1 or _utf16_len(s) > 253:
        return None
    if not s.isascii():
        converted = _to_ascii(s)
        if converted is None:
            return None
        s = converted
    if not _HOST_RE.fullmatch(s):
        return None
    return s


def is_ip(host: str) -> bool:
    return _IP_RE.fullmatch(host) is not None


def suffixes(host: str) -> List[str]:
    """The host and each parent domain above it, most specific first, never a bare top-level name."""
    labels = host.split(".")
    out = [".".join(labels[i:]) for i in range(len(labels) - 1)]
    if len(labels) == 1:
        out.append(host)
    return out


def registrable(host: str, shared_endings: Set[str]) -> str:
    """The part of a host someone registered ("ads.example.co.uk" -> "example.co.uk")."""
    labels = host.split(".")
    for n in range(min(3, len(labels) - 1), 1, -1):
        if ".".join(labels[-n:]) in shared_endings:
            return ".".join(labels[-(n + 1) :])
    return ".".join(labels[-2:])


def link_candidates(url: str) -> List[str]:
    """The names a private link check hashes: the host and each parent domain, most specific first."""
    host = normalize_host(url)
    return suffixes(host) if host else []


def sha256hex(text: str) -> str:
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def summary(c: Dict[str, Any], roles: Dict[str, Any]) -> Dict[str, Any]:
    role = roles.get(c.get("role")) or roles["other"]
    return {
        "id": c["id"], "name": c["name"], "parent": c.get("parent"), "role": c.get("role"),
        "role_label": role["label"], "risk": role.get("risk"), "rated": role.get("risk") is not None,
        "url": f"/v1/company/{c['id']}",
    }


Entry = Tuple[int, Optional[str]]


def _add_list(result: Dict[str, Any], lst: str, name: str, match: str) -> None:
    if lst not in result["lists"]:
        result["lists"].append(lst)
    if not result["match"]:
        result["match"] = {"list": lst, "name": name, "match": match}


def resolve(value: Any, get: Callable[[str], Optional[Entry]], meta: Dict[str, Any]) -> Dict[str, Any]:
    """Looks one host up. ``get(name)`` returns (list bits, company id) or None."""
    host = normalize_host(value)
    if not host:
        return {"error": "invalid_host"}
    result: Dict[str, Any] = {"host": host, "data_collector": False, "kind": "unlisted", "lists": [], "match": None, "company": None}
    if is_ip(host):
        return result
    if host in meta["protected"]:
        result["kind"] = "protected"
        return result

    company_id: Optional[str] = None
    company_rule: Optional[str] = None
    for name in suffixes(host):
        e = get(name)
        if not e:
            continue
        bits, cid = e
        exact = name == host
        if (bits & LIST["collectorExact"]) and exact:
            _add_list(result, "data_collectors", name, "exact")
        if bits & LIST["collectorDomain"]:
            _add_list(result, "data_collectors", name, "exact" if exact else "domain")
        if bits & LIST["scam"]:
            _add_list(result, "scam", name, "exact" if exact else "domain")
        if bits & LIST["adult"]:
            _add_list(result, "adult", name, "exact" if exact else "domain")
        if bits & LIST["gambling"]:
            _add_list(result, "gambling", name, "exact" if exact else "domain")
        if cid and not company_id:
            company_id, company_rule = cid, name

    company = meta["companies"].get(company_id) if company_id else None
    if company:
        result["company"] = summary(company, meta["roles"])
        result["company_match"] = {"name": company_rule, "match": "exact" if company_rule == host else "domain"}
    in_collectors = "data_collectors" in result["lists"]
    result["data_collector"] = in_collectors or bool(company and company.get("data_collector"))
    if not result["company"] and (in_collectors or result["lists"]):
        name = registrable(host, meta["shared_endings"])
        role_id = "scam" if "scam" in result["lists"] else "other"
        role = meta["roles"][role_id]
        result["company"] = {"id": None, "name": name, "role": role_id, "role_label": role["label"], "risk": role.get("risk"), "rated": False}
    lists = result["lists"]
    result["kind"] = (
        "scam" if "scam" in lists
        else "data_collector" if result["data_collector"]
        else "adult" if "adult" in lists
        else "gambling" if "gambling" in lists
        else "service" if company
        else "unlisted"
    )
    return result


class Index:
    """A parsed snapshot turned into a lookup index (the port of fromSnapshot)."""

    def __init__(self, snap: Dict[str, Any]) -> None:
        bits: Dict[str, int] = {}
        for name, names in snap["lists"].items():
            b = _BITS.get(name, 0)
            for n in names:
                bits[n] = bits.get(n, 0) | b
        owner: Dict[str, str] = {}
        for c in snap["companies"]:
            for d in c.get("domains", []):
                owner[d] = c["id"]
        self._bits = bits
        self._owner = owner
        self.meta = {
            "companies": {c["id"]: c for c in snap["companies"]},
            "roles": snap["roles"],
            "shared_endings": set(snap.get("shared_endings", [])),
            "protected": set(snap.get("protected", [])),
        }

    def get(self, name: str) -> Optional[Entry]:
        b = self._bits.get(name)
        c = self._owner.get(name)
        if b is None and c is None:
            return None
        return (b or 0, c)

    def lookup(self, value: Any) -> Dict[str, Any]:
        return resolve(value, self.get, self.meta)
