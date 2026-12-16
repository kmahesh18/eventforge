import hashlib
import hmac
import unittest
from eventforge import EventForge, verify_webhook_signature


class TestEventForgePythonSDK(unittest.TestCase):
    def test_client_init_and_headers(self):
        client = EventForge(api_key="ef_live_abc_123", base_url="http://127.0.0.1:8080/", project_id="proj-1")
        self.assertEqual(client.base_url, "http://127.0.0.1:8080")
        hdrs = client._headers("application/json")
        self.assertEqual(hdrs["Authorization"], "Bearer ef_live_abc_123")
        self.assertEqual(hdrs["X-Project-ID"], "proj-1")

    def test_verify_webhook_signature(self):
        secret = "whsec_unit_test"
        ts = "1734160000"
        body = b'{"event":"job.succeeded"}'
        digest = hmac.new(secret.encode(), f"{ts}.".encode() + body, hashlib.sha256).hexdigest()
        header = f"t={ts},v1={digest}"
        self.assertTrue(verify_webhook_signature(secret, header, body))
        self.assertFalse(verify_webhook_signature("wrong", header, body))
        self.assertFalse(verify_webhook_signature(secret, header, b'{"tampered":1}'))


if __name__ == "__main__":
    unittest.main()
