"""Unit tests against a local mock of the API. Run from libraries/python: python3 -m unittest discover -s tests"""

from __future__ import annotations

import hashlib
import json
import os
import sys
import threading
import time
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, unquote, urlsplit

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "src"))

from privatize import (  # noqa: E402
    VERSION, APIConnectionError, APIError, AuthenticationError, InsufficientCreditError, InvalidRequestError, Privatize,
    PrivatizeError, RateLimitError,
)


def sha(s: str) -> str:
    return hashlib.sha256(s.encode()).hexdigest()


LISTED = {"scam.example.com": ["scam"], "phish.example.org": ["phishing"]}
STAMP = {"list_version": "2026-12-14", "updated_at": "2026-12-20T14:00:00Z", "sources": [{"name": "Test"}]}
COMPANIES = [{"id": i, "name": i.upper(), "parent": None, "role": "ads", "role_label": "Ad network", "risk": "high", "rated": True, "url": f"/v1/company/{i}"} for i in "abcde"]

STATE: dict = {"log": [], "script": {}, "pad_trap": None}


def problem(status: int, code: str, **extra):
    return {"type": f"https://developer.example/docs/errors#{code}", "title": f"Title for {code}.", "status": status, "code": code,
            "detail": "Detail.", "request_id": f"req_p{len(STATE['log'])}", **extra}


class Mock(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):  # quiet
        pass

    def send(self, status, body, headers=None):
        data = body.encode() if isinstance(body, str) else json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/problem+json" if status >= 400 else "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Privatize-Request-Id", f"req_{len(STATE['log'])}")
        for k, v in {"RateLimit-Limit": "100", "RateLimit-Remaining": "99", "RateLimit-Reset": "42", **(headers or {})}.items():
            self.send_header(k, v)
        self.end_headers()
        self.wfile.write(data)

    def handle_any(self):
        length = int(self.headers.get("Content-Length") or 0)
        body = self.rfile.read(length).decode() if length else ""
        u = urlsplit(self.path)
        query = {k: v[0] for k, v in parse_qs(u.query).items()}
        STATE["log"].append({"method": self.command, "path": u.path, "query": query, "headers": {k.lower(): v for k, v in self.headers.items()}, "body": body, "raw": self.path})
        queue = STATE["script"].get(u.path)
        if queue:
            item = queue.pop(0)
            if item == "drop":
                self.close_connection = True
                self.connection.close()
                return
            return self.send(item["status"], item["body"], item.get("headers"))
        if u.path.startswith("/v1/domain/"):
            host = unquote(u.path[len("/v1/domain/"):])
            return self.send(200, {"object": "domain", "host": host, "data_collector": True, "kind": "data_collector", "lists": ["data_collectors"],
                                   "match": {"list": "data_collectors", "name": host, "match": "exact"},
                                   "company": {"id": "meta", "name": "Meta", "parent": None, "role": "social", "role_label": "Social network", "risk": "high", "rated": True, "url": "/v1/company/meta"}, **STAMP})
        if u.path == "/v1/domains":
            d = json.loads(body)["domains"]
            return self.send(200, {"object": "list", "count": len(d), "counted": len(d), "data": [{"host": h, "kind": "unlisted"} for h in d], **STAMP})
        if u.path.startswith("/v1/check/range/"):
            prefix = u.path[len("/v1/check/range/"):]
            matches = [{"suffix": sha(n)[5:], "lists": lists} for n, lists in LISTED.items() if sha(n).startswith(prefix)]
            matches.append({"suffix": "0" * 59, "lists": []})
            if STATE["pad_trap"]:
                matches.append({"suffix": sha(STATE["pad_trap"])[5:], "lists": []})
            return self.send(200, {"object": "hash_range", "prefix": prefix, "hash": "sha256", "padded": True, "count": len(matches), "matches": matches, **STAMP})
        if u.path == "/v1/companies":
            limit = int(query.get("limit", 100))
            after = query.get("starting_after")
            start = next(i for i, c in enumerate(COMPANIES) if c["id"] == after) + 1 if after else 0
            return self.send(200, {"object": "list", "data": COMPANIES[start:start + limit], "has_more": start + limit < len(COMPANIES), **STAMP})
        if u.path == "/v1/check":
            return self.send(200, {"object": "link_check", "host": query.get("url"), "verdict": "not_listed", "match": None, "note": "n", **STAMP})
        self.send(404, problem(404, "not_found"))

    do_GET = do_POST = handle_any


class ClientTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.server = ThreadingHTTPServer(("127.0.0.1", 0), Mock)
        threading.Thread(target=cls.server.serve_forever, daemon=True).start()
        cls.base = f"http://127.0.0.1:{cls.server.server_address[1]}"

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.server.server_close()

    def client(self, **kw) -> Privatize:
        STATE.update(log=[], script={}, pad_trap=None)
        return Privatize("pvz_test_sk_unit", base_url=self.base, initial_retry_delay=0.005, **kw)

    @property
    def log(self):
        return STATE["log"]

    def test_headers_request_id_rate_limit(self):
        c = self.client()
        d = c.lookup_domain("graph.facebook.com")
        self.assertEqual(d.company.name, "Meta")
        self.assertEqual(d["company"]["role_label"], "Social network")
        self.assertEqual(d.list_version, "2026-12-14")
        self.assertEqual(d.request_id, "req_1")
        self.assertEqual((d.rate_limit.limit, d.rate_limit.remaining, d.rate_limit.reset), (100, 99, 42))
        self.assertNotIn("request_id", json.dumps(d), "extras stay out of the data")
        self.assertEqual(self.log[0]["headers"]["authorization"], "Bearer pvz_test_sk_unit")
        self.assertEqual(self.log[0]["headers"]["user-agent"], f"privatize-python/{VERSION}")
        self.assertTrue(c.test_mode)
        self.assertNotIn("pvz_test", repr(c))

    def test_needs_a_key(self):
        saved = os.environ.pop("PRIVATIZE_API_KEY", None)
        try:
            with self.assertRaises(AuthenticationError) as cm:
                Privatize()
            self.assertTrue(cm.exception.is_invalid_key)
        finally:
            if saved is not None:
                os.environ["PRIVATIZE_API_KEY"] = saved

    def test_problem_json_fields(self):
        c = self.client()
        STATE["script"]["/v1/domain/x.com"] = [{"status": 402, "body": problem(402, "insufficient_credit")}]
        with self.assertRaises(InsufficientCreditError) as cm:
            c.lookup_domain("x.com")
        e = cm.exception
        self.assertIsInstance(e, PrivatizeError)
        self.assertEqual((e.status, e.code, e.title, e.detail, e.request_id), (402, "insufficient_credit", "Title for insufficient_credit.", "Detail.", "req_p0"))
        self.assertEqual(e.doc_url, "https://developer.example/docs/errors#insufficient_credit")
        self.assertTrue(e.is_insufficient_credit)
        self.assertFalse(e.is_rate_limited)
        self.assertEqual(len(self.log), 1, "4xx other than 429 is never retried")

    def test_invalid_key_not_retried(self):
        c = self.client()
        STATE["script"]["/v1/domain/x.com"] = [{"status": 401, "body": problem(401, "invalid_key")}]
        with self.assertRaises(AuthenticationError) as cm:
            c.lookup_domain("x.com")
        self.assertTrue(cm.exception.is_invalid_key)
        self.assertEqual(len(self.log), 1)

    def test_non_json_error_body(self):
        c = self.client(max_retries=0)
        STATE["script"]["/v1/domain/x.com"] = [{"status": 502, "body": "<html>", "headers": {"Content-Type": "text/html"}}]
        with self.assertRaises(APIError) as cm:
            c.lookup_domain("x.com")
        self.assertEqual(cm.exception.code, "http_502")

    def test_retries_5xx_then_succeeds(self):
        c = self.client(max_retries=4)
        STATE["script"]["/v1/domain/x.com"] = [{"status": s, "body": problem(s, "internal_error")} for s in (500, 502, 503, 504)]
        self.assertEqual(c.lookup_domain("x.com").host, "x.com")
        self.assertEqual(len(self.log), 5)

    def test_gives_up_after_max_retries(self):
        c = self.client(max_retries=2)
        STATE["script"]["/v1/domain/x.com"] = [{"status": 503, "body": problem(503, "unavailable")} for _ in range(4)]
        with self.assertRaises(APIError) as cm:
            c.lookup_domain("x.com")
        self.assertEqual(cm.exception.status, 503)
        self.assertEqual(len(self.log), 3)

    def test_429_honours_retry_after(self):
        c = self.client()
        STATE["script"]["/v1/domain/x.com"] = [
            {"status": 429, "body": problem(429, "rate_limited", retry_after=0.3)},
            {"status": 429, "body": problem(429, "rate_limited"), "headers": {"Retry-After": "1"}},
        ]
        t0 = time.monotonic()
        c.lookup_domain("x.com")
        self.assertEqual(len(self.log), 3)
        self.assertGreaterEqual(time.monotonic() - t0, 1.25)

    def test_429_after_retries_is_rate_limit_error(self):
        c = self.client(max_retries=0)
        STATE["script"]["/v1/domain/x.com"] = [{"status": 429, "body": problem(429, "rate_limited", retry_after=60)}]
        with self.assertRaises(RateLimitError) as cm:
            c.lookup_domain("x.com")
        self.assertTrue(cm.exception.is_rate_limited)
        self.assertEqual(cm.exception.retry_after, 60)

    def test_network_errors_retried(self):
        c = self.client()
        STATE["script"]["/v1/domain/x.com"] = ["drop", "drop"]
        self.assertEqual(c.lookup_domain("x.com").host, "x.com")
        self.assertEqual(len(self.log), 3)

    def test_network_errors_that_persist(self):
        c = Privatize("pvz_test_sk_unit", base_url="http://127.0.0.1:1", max_retries=1, initial_retry_delay=0.001)
        with self.assertRaises(APIConnectionError) as cm:
            c.lookup_domain("x.com")
        self.assertEqual(cm.exception.code, "connection_error")
        self.assertIsNone(cm.exception.status)

    def test_timeout(self):
        import socket
        sock = socket.socket()
        sock.bind(("127.0.0.1", 0))
        sock.listen(1)  # accepts, never answers
        try:
            c = Privatize("pvz_test_sk_unit", base_url=f"http://127.0.0.1:{sock.getsockname()[1]}", max_retries=0, timeout=0.2)
            with self.assertRaises(APIConnectionError) as cm:
                c.lookup_domain("x.com")
            self.assertEqual(cm.exception.code, "timeout")
        finally:
            sock.close()

    def test_idempotency_key_reused_on_retries(self):
        c = self.client()
        STATE["script"]["/v1/domains"] = [{"status": 500, "body": problem(500, "internal_error")}, "drop"]
        r = c.lookup_domains(["a.com", "b.com"])
        self.assertEqual(r["count"], 2)
        self.assertEqual(len(self.log), 3)
        keys = [entry["headers"].get("idempotency-key") for entry in self.log]
        self.assertTrue(keys[0] and len(keys[0]) >= 16)
        self.assertEqual(set(keys), {keys[0]}, "same key on every attempt")
        self.assertEqual(json.loads(self.log[0]["body"]), {"domains": ["a.com", "b.com"]})
        c.lookup_domains(["a.com"], idempotency_key="mine-1")
        self.assertEqual(self.log[-1]["headers"]["idempotency-key"], "mine-1")

    def test_batch_checked_before_sending(self):
        c = self.client()
        with self.assertRaises(InvalidRequestError) as cm:
            c.lookup_domains([])
        self.assertEqual(cm.exception.code, "missing_domains")
        with self.assertRaises(InvalidRequestError) as cm:
            c.lookup_domains(["a.com"] * 1001)
        self.assertEqual((cm.exception.code, cm.exception.status), ("too_many_domains", None))
        self.assertEqual(self.log, [])

    def test_private_check_parent_domain_prefixes_only(self):
        c = self.client()
        r = c.check_link_privately("https://login.a.scam.example.com/pay?x=1")
        self.assertEqual((r.host, r.verdict, r.match), ("login.a.scam.example.com", "listed", {"name": "scam.example.com", "match": "domain", "lists": ["scam"]}))
        self.assertEqual(r.object, "link_check")
        self.assertEqual(r.list_version, "2026-12-14")
        self.assertTrue(r.request_id)
        for entry in self.log:
            self.assertRegex(entry["path"], r"^/v1/check/range/[0-9a-f]{5}$")
            self.assertEqual(entry["headers"]["privatize-padding"], "true")
            self.assertNotIn("example.com", json.dumps(entry), "the link never leaves this machine")
        self.assertEqual(len(self.log), 3, "stops at the first (most specific) listed name")

    def test_private_check_exact_clean_and_padding(self):
        c = self.client()
        self.assertEqual(c.check_link_privately("phish.example.org").match, {"name": "phish.example.org", "match": "exact", "lists": ["phishing"]})
        STATE.update(log=[], pad_trap="clean.example.net")
        clean = c.check_link_privately("https://clean.example.net/")
        self.assertEqual((clean.verdict, clean.match), ("not_listed", None))
        self.assertEqual(len(self.log), 2)
        with self.assertRaises(InvalidRequestError) as cm:
            c.check_link_privately("not a link")
        self.assertEqual(cm.exception.code, "invalid_url")

    def test_pagination(self):
        c = self.client()
        page = c.list_companies(limit=2, role="ads")
        self.assertEqual([x.id for x in page.data], ["a", "b"])
        self.assertTrue(page.has_more)
        self.assertEqual(self.log[0]["query"]["role"], "ads")
        STATE["log"].clear()
        self.assertEqual([x.id for x in c.iter_companies(limit=2)], ["a", "b", "c", "d", "e"])
        self.assertEqual([e["query"].get("starting_after") for e in self.log], [None, "b", "d"])

    def test_check_link_query(self):
        c = self.client()
        r = c.check_link("https://example.com/a b")
        self.assertEqual(r.verdict, "not_listed")
        self.assertEqual(self.log[0]["query"]["url"], "https://example.com/a b")


if __name__ == "__main__":
    unittest.main()
