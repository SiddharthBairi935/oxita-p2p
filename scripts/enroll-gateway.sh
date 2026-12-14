#!/usr/bin/env bash
set -euo pipefail

# Enroll a Linux RTSP gateway with Oxita P2P. The enrollment key is an
# operator/VMS-backend secret and must never be copied into camera firmware
# or a VMS client.
: "${P2P_BASE_URL:?Set P2P_BASE_URL, e.g. http://127.0.0.1:8080}"
: "${P2P_ENROLLMENT_KEY:?Set P2P_ENROLLMENT_KEY}"
: "${P2P_TENANT_ID:?Set P2P_TENANT_ID}"

DISPLAY_NAME="${P2P_DISPLAY_NAME:-Oxita camera test gateway}"
OUTPUT_FILE="${P2P_CREDENTIALS_FILE:-deploy/.env.gateway}"

command -v curl >/dev/null 2>&1 || { echo "curl is required" >&2; exit 1; }
command -v python3 >/dev/null 2>&1 || { echo "python3 is required" >&2; exit 1; }

payload="$(P2P_TENANT_ID="$P2P_TENANT_ID" P2P_DISPLAY_NAME="$DISPLAY_NAME" python3 -c 'import json,os; print(json.dumps({"tenant_id":os.environ["P2P_TENANT_ID"],"display_name":os.environ["P2P_DISPLAY_NAME"],"endpoint_type":"gateway"}))')"
response="$(curl --fail-with-body --silent --show-error \
  -X POST "${P2P_BASE_URL%/}/v1/devices/enroll" \
  -H "Authorization: Bearer ${P2P_ENROLLMENT_KEY}" \
  -H "Content-Type: application/json" \
  --data "$payload")"

PYTHONPATH="$(dirname "$0")${PYTHONPATH:+:$PYTHONPATH}" python3 - "$OUTPUT_FILE" "$response" <<'PY'
import os, pathlib, shlex, sys
from enrollment_response import credentials_from_response

path = pathlib.Path(sys.argv[1])
device_id, device_token = credentials_from_response(sys.argv[2])
path.parent.mkdir(parents=True, exist_ok=True)
existing = path.read_text() if path.exists() else ""
lines = [line for line in existing.splitlines() if not line.startswith(("OXITA_P2P_DEVICE_ID=", "OXITA_P2P_DEVICE_TOKEN="))]
lines += [f"OXITA_P2P_DEVICE_ID={shlex.quote(device_id)}", f"OXITA_P2P_DEVICE_TOKEN={shlex.quote(device_token)}"]
path.write_text("\n".join(lines) + "\n")
os.chmod(path, 0o600)
print(f"Gateway enrolled. Credentials written to {path} (permissions 0600).")
print("The device token is shown only in the protected file and is not printed.")
PY
