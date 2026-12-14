"""Validation helpers for the Oxita P2P device enrollment API response."""
import json


def credentials_from_response(response_text):
    """Return (device_id, device_token) from the API's EnrollResponse JSON."""
    try:
        data = json.loads(response_text)
    except (TypeError, json.JSONDecodeError) as exc:
        raise ValueError("Enrollment API returned invalid JSON.") from exc

    device = data.get("device") if isinstance(data, dict) else None
    device_id = device.get("device_id") if isinstance(device, dict) else None
    device_token = data.get("device_token") if isinstance(data, dict) else None
    if not isinstance(device_id, str) or not device_id.strip():
        raise ValueError("Enrollment response is missing device.device_id.")
    if not isinstance(device_token, str) or not device_token.strip():
        raise ValueError("Enrollment response is missing device_token.")
    return device_id, device_token
