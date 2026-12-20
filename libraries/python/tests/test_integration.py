"""Integration test against a running API (the local dev server by default). Uses the public demo key: 10 requests a
minute, so this file makes 6 counted calls.

Run from libraries/python: PRIVATIZE_INTEGRATION=1 python3 -m unittest tests.test_integration
"""

from __future__ import annotations

import os
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "src"))

from privatize import AuthenticationError, PermissionDeniedError, Privatize  # noqa: E402
from privatize.offline import load_snapshot  # noqa: E402

RUN = os.environ.get("PRIVATIZE_INTEGRATION") == "1"
BASE = os.environ.get("PRIVATIZE_API_BASE", "http://localhost:8917")
DEMO = "pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01"
LISTED_LINK = "https://1-apple.com.tw/login"  # on the scam feed in the local data
SNAPSHOT = ROOT.parents[1] / "lists" / "dist" / "snapshot" / "privatize-snapshot.json.gz"


@unittest.skipUnless(RUN, "set PRIVATIZE_INTEGRATION=1")
class IntegrationTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.client = Privatize(os.environ.get("PRIVATIZE_API_KEY") or DEMO, base_url=BASE)

    def test_1_lookup_and_offline_agree(self):
        d = self.client.lookup_domain("graph.facebook.com")
        self.assertEqual(d.company.name, "Meta")
        self.assertEqual(d.company.role_label, "Social network")
        self.assertTrue(d.list_version and d.updated_at and isinstance(d.sources, list))
        self.assertTrue(d.request_id.startswith("req_"))
        self.assertIsInstance(d.rate_limit.limit, int)
        if SNAPSHOT.exists():
            off = load_snapshot(SNAPSHOT)
            if off.list_version == d.list_version:
                o = off.lookup_domain("graph.facebook.com")
                for k in ("host", "data_collector", "kind", "lists", "match", "company"):
                    self.assertEqual(o[k], d[k], k)

    def test_2_companies(self):
        meta = self.client.get_company("meta")
        self.assertEqual(meta.object, "company")
        self.assertIn("graph.facebook.com", meta.domains)
        page = self.client.list_companies(limit=2)
        self.assertEqual(len(page.data), 2)
        self.assertIsInstance(page.has_more, bool)

    def test_3_private_equals_plain(self):
        plain = self.client.check_link(LISTED_LINK)
        priv = self.client.check_link_privately(LISTED_LINK)
        self.assertEqual(plain.verdict, "listed")
        self.assertEqual((priv.host, priv.verdict, priv.match), (plain.host, plain.verdict, plain.match))
        self.assertEqual(priv.list_version, plain.list_version)

    def test_4_errors(self):
        bad = Privatize("pvz_live_sk_not_a_real_key", base_url=BASE, max_retries=0)
        with self.assertRaises(AuthenticationError) as cm:
            bad.lookup_domain("example.org")
        self.assertTrue(cm.exception.is_invalid_key)
        self.assertTrue(cm.exception.request_id.startswith("req_"))
        self.assertTrue(cm.exception.doc_url.endswith("errors#invalid_key"))
        if not os.environ.get("PRIVATIZE_API_KEY"):
            with self.assertRaises(PermissionDeniedError):
                self.client.lookup_domains(["example.org"])


if __name__ == "__main__":
    unittest.main()
