"""Offline lookups give the same answers as the reference algorithm (lists/lib/lookup.mjs)."""

from __future__ import annotations

import gzip
import json
import sys
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "src"))

from privatize import InvalidRequestError  # noqa: E402
from privatize.offline import OfflineLookup, link_candidates, load_snapshot  # noqa: E402

FIXTURES = ROOT.parent / "tools" / "fixtures"
REAL = ROOT.parents[1] / "lists" / "dist" / "snapshot" / "privatize-snapshot.json.gz"
MINI = json.loads((FIXTURES / "mini-snapshot.json").read_text())


def strip(r):
    return {k: v for k, v in r.items() if k not in ("object", "list_version", "updated_at", "sources")}


def answer(off, value):
    try:
        return strip(off.lookup_domain(value))
    except InvalidRequestError as e:
        return {"error": e.code}


class OfflineTest(unittest.TestCase):
    def test_answers_like_the_api(self):
        off = OfflineLookup(MINI)
        r = off.lookup_domain("graph.facebook.com")
        self.assertEqual(r.object, "domain")
        self.assertEqual(r.company.name, "Meta")
        self.assertEqual(r.company.role_label, "Social network")
        self.assertEqual(r.list_version, "2026-12-14")
        self.assertEqual(r.sources, MINI["sources"])
        with self.assertRaises(InvalidRequestError):
            off.lookup_domain("not a host")
        b = off.lookup_domains(["doubleclick.net", "DoubleClick.net", "bad host"])
        self.assertEqual(b["count"], 2)
        self.assertEqual(b["data"][1], {"host": "bad host", "error": "invalid_host"})

    def test_loads_gzip_json_and_bytes(self):
        with tempfile.TemporaryDirectory() as d:
            gz, plain = Path(d, "s.json.gz"), Path(d, "s.json")
            gz.write_bytes(gzip.compress(json.dumps(MINI).encode()))
            plain.write_text(json.dumps(MINI))
            for src in (gz, str(plain), gzip.compress(json.dumps(MINI).encode()), MINI):
                self.assertEqual(load_snapshot(src).lookup_domain("ad.doubleclick.net").company.id, "google-ads")

    def test_downloads(self):
        body = gzip.compress(json.dumps(MINI).encode())

        class H(BaseHTTPRequestHandler):
            def log_message(self, *a):
                pass

            def do_GET(self):
                self.send_response(200 if self.path == "/v1/snapshot" else 404)
                self.send_header("Content-Type", "application/gzip")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

        server = ThreadingHTTPServer(("127.0.0.1", 0), H)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            off = load_snapshot(None, base_url=f"http://127.0.0.1:{server.server_address[1]}")
            self.assertEqual(off.lookup_domain("api.stripe.com").kind, "service")
        finally:
            server.shutdown()
            server.server_close()

    def test_parity_tricky_inputs(self):
        off = OfflineLookup(MINI)
        for case in json.loads((FIXTURES / "parity-mini.json").read_text()):
            with self.subTest(input=case["input"]):
                self.assertEqual(answer(off, case["input"]), case["result"])
                self.assertEqual(link_candidates(case["input"]), case["candidates"])

    @unittest.skipUnless(REAL.exists(), "lists/dist snapshot not here")
    def test_parity_real_names(self):
        off = load_snapshot(REAL)
        exp = json.loads(gzip.decompress((FIXTURES / "parity-real.json.gz").read_bytes()))
        if exp["list_version"] != off.list_version:
            self.skipTest("regenerate with tools/make-parity.mjs after a list update")
        bad = [(c["input"], answer(off, c["input"]), c["result"]) for c in exp["cases"] if answer(off, c["input"]) != c["result"]]
        self.assertEqual(bad[:3], [], f"{len(bad)} of {len(exp['cases'])} differ")


if __name__ == "__main__":
    unittest.main()
