# First real-camera P2P test (Linux RTSP gateway)

This runbook is for the **gateway-based test path**. It does not require a camera firmware change, but it does require a camera RTSP stream that is reachable from the Linux machine running the gateway.

> This test proves camera-to-gateway RTSP ingest and gateway-to-client WebRTC only after a compatible VMS/WebRTC viewer obtains an authorized session. The P2P repository does not itself provide a finished desktop GUI viewer. Desktop/mobile client integration and native camera firmware are separate workstreams.

## 1. Check the camera first

1. Put the Oxita camera and Linux gateway machine on the same LAN.
2. Find the camera's IP address from its local web UI/router/device discovery.
3. Enable RTSP on the camera if it is disabled.
4. Obtain the RTSP URL and a dedicated read-only camera account. Do not paste camera credentials into GitHub, issues, chat logs or committed files.
5. Verify the stream locally from the gateway machine with an RTSP-capable player (for example, VLC). Confirm it is H.264 for the simplest first test. H.265/audio forwarding is implemented in the gateway, but client/browser codec compatibility must be verified.

If RTSP is unavailable, do not guess vendor URLs. Use the camera's official stream settings or model documentation.

## 2. Start the local P2P services

From the repository root:

```bash
cp deploy/.env.example deploy/.env
```

Replace every example secret with a different high-entropy random value. Configure:
- `POSTGRES_PASSWORD`
- `OXITA_P2P_ENROLLMENT_KEY`
- `OXITA_P2P_SESSION_SIGNING_KEY`
- `TURN_SHARED_SECRET`
- `OXITA_P2P_STUN_URLS` and `OXITA_P2P_TURN_URLS` with an address reachable by the test client and gateway.

For a same-LAN test, use the Linux gateway host's LAN IP for STUN/TURN advertisement, not `localhost` and not the Docker service name. Open the coturn listening and relay UDP ports on the host firewall. For remote-network testing, use a publicly reachable server address and correctly configured NAT/firewall rules.

Start signaling, PostgreSQL and coturn:

```bash
docker compose --env-file deploy/.env -f deploy/docker-compose.dev.yml up -d --build postgres turn signaling
curl --fail http://127.0.0.1:8080/healthz
curl --fail http://127.0.0.1:8080/readyz
```

Do not expose the enrollment key or session-signing key to the camera, gateway, browser or mobile app.

## 3. Enroll the Linux gateway

Enrollment must be performed by a trusted operator/VMS backend, never by a public client. The repository includes a helper:

```bash
P2P_BASE_URL=http://127.0.0.1:8080 \
P2P_ENROLLMENT_KEY='your-enrollment-key' \
P2P_TENANT_ID='your-test-tenant-id' \
P2P_DISPLAY_NAME='Oxita camera test gateway' \
bash scripts/enroll-gateway.sh
```

The helper stores the one-time device ID/token in `deploy/.env.gateway` with owner-only file permissions. Keep this file out of Git and backups that are not protected. If enrollment is repeated, the new credentials replace the previous gateway credentials in that file.

## 4. Configure the camera source

Edit `deploy/.env` and set the RTSP URL, for example:

```dotenv
OXITA_GATEWAY_RTSP_URL=rtsp://camera-user:URL-ENCODED-PASSWORD@192.168.1.50:554/your-camera-stream
```

Use the exact RTSP path supplied by the camera. URL-encode special characters in the username/password. Alternatively, configure `OXITA_GATEWAY_RTSP_SOURCES` as a JSON object keyed by the `source_id` that the VMS will authorize, for example:

```dotenv
OXITA_GATEWAY_RTSP_SOURCES={"front-door":"rtsp://user:password@192.168.1.50:554/path","warehouse":"rtsp://user:password@192.168.1.51:554/path"}
```

Do not commit populated environment files. Prefer a secrets manager for shared or production deployments.

## 5. Start the gateway

Use both environment files so Compose receives the common service secrets and the enrolled gateway credentials:

```bash
docker compose --env-file deploy/.env --env-file deploy/.env.gateway \
  -f deploy/docker-compose.dev.yml --profile gateway up -d --build gateway
docker compose --env-file deploy/.env --env-file deploy/.env.gateway \
  -f deploy/docker-compose.dev.yml logs -f gateway
```

The gateway must be able to reach the camera's RTSP port on the LAN and the signaling service. A successful gateway startup/registration does not yet mean a viewer session has been negotiated.

## 6. Complete the authorized viewer session

A VMS backend must:
1. Authenticate the user and verify tenant ownership, camera assignment, role and live-view permission.
2. Sign a short-lived HS256 session grant using the shared P2P session-signing key. Required claims are documented in [signaling-api.md](signaling-api.md); include the gateway `device_id`, `tenant_id`, `media:view` scope, issuer `oxita-vms`, audience `oxita-p2p`, subject, expiry and issued-at. For a multi-source gateway, include the authorized `source_id`.
3. Call `POST /v1/sessions` with that grant.
4. Connect the viewer WebSocket using the returned one-session `client_token`.
5. Implement WebRTC offer/answer/ICE negotiation and render the received track.

The P2P service deliberately does not mint user permissions itself. Never create a production viewer grant from an untrusted browser/mobile client or expose the session-signing key there.

## 7. What counts as a successful test?

- `/healthz` and `/readyz` succeed.
- The gateway authenticates and maintains its device WebSocket connection.
- A trusted VMS backend creates a session for the enrolled gateway and authorized camera source.
- The gateway opens the RTSP stream and completes WebRTC negotiation.
- The viewer receives and renders live video.
- Repeat with the viewer on a different network; verify direct ICE where possible and TURN relay when direct connectivity fails.
- Close/revoke the session and confirm media stops.

## Current boundary / what this runbook does not claim

- A green CI run is not a physical camera acceptance test.
- This repository contains the Linux RTSP gateway and signaling service, not a completed desktop/mobile UI viewer.
- Native camera firmware P2P still requires the exact camera SoC, SDK, secure storage, TLS/WebSocket and encoder integration.
- Remote access requires a reachable P2P deployment and correct TURN public IP/DNS, TLS certificate and firewall/relay-port configuration.
- Real symmetric-NAT/CGNAT, mobile handover, sustained multi-camera load and hardware codec behavior remain acceptance tests.
