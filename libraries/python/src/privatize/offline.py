"""Offline lookups: answer lookup_domain on this machine from the weekly snapshot, with the same algorithm as the API.

Nothing you look up leaves the machine.

    from privatize.offline import load_snapshot
    offline = load_snapshot("privatize-snapshot.json.gz")   # or load_snapshot() to download it (free)
    offline.lookup_domain("graph.facebook.com").company.name   # 'Meta'

MIT License. Copyright 2026 The Okay Company.
"""

from __future__ import annotations

import gzip
import json
import os
import urllib.error
import urllib.request
from pathlib import Path
from typing import Any, Dict, Iterable, List, Optional, Union, cast

from ._errors import APIConnectionError, InvalidRequestError, PrivatizeError
from ._hosts import DEFAULT_BASE_URL
from ._lookup import Index, link_candidates, normalize_host
from ._types import Domain, DomainList, PrivatizeObject
from ._version import VERSION

__all__ = ["OfflineLookup", "load_snapshot", "download_snapshot", "normalize_host", "link_candidates"]

MAX_BATCH = 1000


class OfflineLookup:
    """A loaded snapshot. Make one with load_snapshot()."""

    def __init__(self, snapshot: Dict[str, Any]) -> None:
        if not isinstance(snapshot, dict) or "lists" not in snapshot or not isinstance(snapshot.get("companies"), list):
            raise InvalidRequestError("invalid_snapshot", "That isn't a Privatize snapshot.")
        self._index = Index(snapshot)
        self.list_version: str = snapshot.get("list_version", "")
        self.map_version: Optional[str] = snapshot.get("map_version")
        self.updated_at: str = snapshot.get("updated_at", "")
        self.sources: List[Dict[str, Any]] = snapshot.get("sources", [])
        self.company_count = len(snapshot["companies"])

    def _stamp(self) -> Dict[str, Any]:
        return {"list_version": self.list_version, "updated_at": self.updated_at, "sources": self.sources}

    def lookup_domain(self, host: str) -> Domain:
        """The same answer GET /v1/domain/{host} gives, worked out here."""
        r = self._index.lookup(host)
        if "error" in r:
            raise InvalidRequestError("invalid_host", "That isn't a domain or hostname.", param="host")
        return cast(Domain, PrivatizeObject.wrap({"object": "domain", **r, **self._stamp()}))

    def lookup_domains(self, hosts: Iterable[str]) -> DomainList:
        """The same answer POST /v1/domains gives (repeats answered once, invalid names marked), worked out here."""
        hosts = list(hosts)
        if not hosts:
            raise InvalidRequestError("missing_domains", "Send at least one domain.", param="domains")
        if len(hosts) > MAX_BATCH:
            raise InvalidRequestError("too_many_domains", f"At most {MAX_BATCH} domains a request.", param="domains")
        unique = list(dict.fromkeys(str(d).strip().lower() for d in hosts))
        data = []
        for d in unique:
            r = self._index.lookup(d)
            data.append({"host": d, "error": "invalid_host"} if "error" in r else r)
        return cast(DomainList, PrivatizeObject.wrap({"object": "list", "count": len(data), "counted": 0, "data": data, **self._stamp()}))


def load_snapshot(source: Union[str, os.PathLike, bytes, Dict[str, Any], None] = None, **download_options: Any) -> OfflineLookup:
    """Loads a snapshot: a path to the .json.gz (or plain .json) file, its bytes, an already-parsed dict, or None to
    download it from GET /v1/snapshot."""
    if isinstance(source, dict):
        return OfflineLookup(source)
    if source is None:
        data = download_snapshot(**download_options)
    elif isinstance(source, (bytes, bytearray)):
        data = bytes(source)
    else:
        data = Path(source).read_bytes()
    if data[:2] == b"\x1f\x8b":
        data = gzip.decompress(data)
    return OfflineLookup(json.loads(data.decode("utf-8")))


def download_snapshot(
    *, base_url: Optional[str] = None, api_key: Optional[str] = None, save_to: Union[str, os.PathLike, None] = None, timeout: float = 120.0
) -> bytes:
    """Downloads the snapshot's gzip bytes (free, no key needed). Saves them too when ``save_to`` is given."""
    base = (base_url or os.environ.get("PRIVATIZE_API_BASE") or DEFAULT_BASE_URL).rstrip("/")
    headers = {"Accept": "application/gzip", "User-Agent": f"privatize-python/{VERSION}"}
    key = api_key or os.environ.get("PRIVATIZE_API_KEY")
    if key:
        headers["Authorization"] = f"Bearer {key}"
    try:
        with urllib.request.urlopen(urllib.request.Request(base + "/v1/snapshot", headers=headers), timeout=timeout) as res:
            data = res.read()
    except urllib.error.HTTPError as e:
        try:
            body = json.loads(e.read().decode("utf-8"))
        except ValueError:
            body = None
        raise PrivatizeError.from_response(e.code, body, dict(e.headers.items()) if e.headers else None) from None
    except OSError as e:
        raise APIConnectionError("connection_error", "Couldn't download the snapshot.", detail=str(e)) from e
    if save_to is not None:
        Path(save_to).write_bytes(data)
    return data
