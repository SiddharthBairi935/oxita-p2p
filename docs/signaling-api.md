# Signaling API — Current MVP

This describes the first signaling-service implementation. It is a development milestone, not a production-ready control plane. The registry and sessions are in-memory and are lost on process restart.

## 1. Configuration

Required:
- `OXITA_P2P_ENROLLMENT_KEY`: high-entropy secret used only by a trusted provisioning backend to enroll devices.
- `OXITA_P2P_SESSION_SIGNING_KEY`: separate high-entropy HS256 key shared with the VMS authorization service.

Optional:
- `OXITA_P2P_STUN_URLS`: comma-separated STUN URLs.
- `OXITA_P2P_TURN_URLS`: comma-separated TURN URLs.
- `OXITA_P2P_TURN_SHARED_SECRET`: coturn REST shared secret. Required before TURN credentials are returned.
- `OXITA_P2P_HTTP_ADDR`: listen address (default `:8080`).

Never use the example values in a deployed environment. Production should use a secret manager and TLS termination or native TLS.

## 2. Enroll a device

`POST /v1/devices/enroll`

Authorization: `Bearer <OXITA_P2P_ENROLLMENT_KEY>`

Request:
```json
{
  "tenant_id": "tenant-opaque-id",
  "display_name": "Oxita camera / gateway",
  "endpoint_type": "camera"
}
```

Allowed endpoint types: `camera`, `gateway`.

Response includes the generated opaque `device_id` and a high-entropy `device_token`. The raw token is returned only at enrollment; the service stores only its SHA-256 hash. Store the token securely on the endpoint. The current MVP stores device records in memory, so restarting the service invalidates all enrolled devices.

The enrollment key must never be embedded in firmware, desktop or mobile apps. Enrollment must be performed by a trusted provisioning/VMS backend.

## 3. Device connection

`GET /v1/devices/{device_id}/ws`

WebSocket upgrade with `Authorization: Bearer <device_token>`.

A connected endpoint remains online while the socket is open. The server sends `session.request` messages when an authorized client asks to view that endpoint.

## 4. Rotate or revoke a device

`POST /v1/devices/{device_id}/rotate-token`

Authorization: `Bearer <current_device_token>`

Issues a new high-entropy device token and invalidates all sessions belonging to that endpoint. The old token is no longer accepted. The new token is returned once and must be securely persisted by the endpoint before reconnecting.

`DELETE /v1/devices/{device_id}`

Authorization: `Bearer <OXITA_P2P_ENROLLMENT_KEY>`

Revokes the endpoint, removes its active sessions and closes its current device socket. This operation is intended for a trusted provisioning/VMS backend only.

## 5. VMS session grant

The VMS backend signs a short-lived HS256 JWT with the configured session signing key. Required claims:

- `iss`: `oxita-vms`
- `aud`: `oxita-p2p`
- `sub`: authenticated VMS client/user session identifier
- `tenant_id`: tenant that owns the device
- `device_id`: target Oxita device or gateway ID
- `scopes`: must contain `media:view`
- `exp`: required expiry; keep it short-lived
- `iat`, `jti`: recommended

The P2P service validates signature, issuer, audience, expiry, tenant/device association and `media:view`. The VMS remains the authority for user and camera permissions.

## 6. Create a media session

`POST /v1/sessions`

Authorization: `Bearer <VMS-signed-session-grant>`

Returns a short-lived `session_id`, a one-session `client_token`, expiry and configured ICE server credentials. The device must already be connected. The service sends `session.request` to the device.

The VMS grant must only be minted after checking user, tenant, camera assignment, device status, role and live-view permission. A media grant does not authorize PTZ, reboot, network changes or firmware updates.

## 7. Client signaling socket

`GET /v1/sessions/{session_id}/ws`

WebSocket upgrade with `Authorization: Bearer <client_token>`.

The server relays typed JSON signaling messages between the authorized client and the registered device. Supported message types:
- `session.offer`
- `session.answer`
- `session.ice_candidate`
- `session.connected`
- `session.failed`
- `session.close`

Every message must include the exact `session_id`. Maximum message size is 64 KiB. Messages are not a media stream; clients/endpoints must implement WebRTC or another agreed media stack to consume the negotiated session.

## 8. ICE and TURN

When configured, the service returns STUN URLs and time-limited coturn REST credentials. TURN is not bundled or automatically deployed by this service. Operators must deploy and monitor coturn separately, configure its shared secret to match `OXITA_P2P_TURN_SHARED_SECRET`, and expose appropriate UDP/TCP and relay port ranges.

No ICE servers are returned when none are configured. Never expose a permanent TURN password to clients.

## 9. Known MVP limitations

- In-memory device/session registry; restart loses registrations and active sessions.
- No database, cluster coordination, multi-instance routing or durable audit log.
- Expired sessions are periodically cleaned in the single process; this is not distributed cleanup.
- Token rotation/revocation is process-local and not durable because the registry is in memory.
- No native WebRTC media implementation in firmware, gateway, desktop or mobile.
- No built-in TURN server; coturn must be separately operated.
- No production TLS, rate limiting, abuse controls, tenant quotas or observability stack.
- WebSocket browser-origin policy and browser authentication need an explicit deployment review.
