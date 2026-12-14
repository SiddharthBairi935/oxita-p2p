import json
import unittest

from enrollment_response import credentials_from_response


class EnrollmentResponseTests(unittest.TestCase):
    def test_parses_actual_nested_api_response(self):
        response = {
            "device": {
                "device_id": "device-123",
                "tenant_id": "tenant-456",
                "display_name": "Test gateway",
                "endpoint_type": "gateway",
                "created_at": "2026-12-14T00:00:00Z",
            },
            "device_token": "secret-token",
        }
        self.assertEqual(
            credentials_from_response(json.dumps(response)),
            ("device-123", "secret-token"),
        )

    def test_rejects_old_incorrect_top_level_device_id_shape(self):
        with self.assertRaisesRegex(ValueError, "device.device_id"):
            credentials_from_response(
                json.dumps({"device_id": "device-123", "device_token": "secret-token"})
            )

    def test_rejects_missing_device_token(self):
        with self.assertRaisesRegex(ValueError, "device_token"):
            credentials_from_response(
                json.dumps({"device": {"device_id": "device-123"}})
            )

    def test_rejects_invalid_json(self):
        with self.assertRaisesRegex(ValueError, "invalid JSON"):
            credentials_from_response("{not-json")


if __name__ == "__main__":
    unittest.main()
