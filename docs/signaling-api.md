# Signaling API — Development MVP

The service now uses PostgreSQL for durable device credentials and active session records when configured. It remains a development milestone, not a production-ready control plane. Device presence and cross-instance signaling use PostgreSQL leases and a durable queue. A viewer WebSocket may attach to any replica; the service hydrates its session from PostgreSQL and moves queued messages to the active viewer instance. The production Caddy proxy enables optional cookie affinity to reduce cross-instance hops.

## 1. Configuration

Required:
- `DATABASE_URL`: PostgreSQL connection string. The service refuses to start without it and applies the initial schema automatically.
- `OXITA_P2P_ENROLLMENT_KEY`: high-entropy secret used only by a trusted provisioning backend to enroll devices.
- `OXITA_P2P_SESSION_SIGNING_KEY`: separate high-entropy HS256 key shared with the VMS authorization service.

Optional:
- `OXITA_P2P_TENANT_MAX_DEVICES`: per-tenant device cap (default `1000`).
- `OXITA_P2P_TENANT_MAX_SESSIONS`: per-tenant active-session cap (default `100`).
- `OXITA_P2P_STUN_URLS`: comma-separated STUN URLs.
- `OXITA_P2P_TURN_URLS`: comma-separated TURN URLs.
- `OXITA_P2P_TURN_SHARED_SECRET`: coturn REST shared secret. Required before TURN credentials are returned.
- `OXITA_P2P_HTTP_ADDR`: listen address (default `:8080`).
- `OXITA_P2P_INSTANCE_ID`: optional unique instance label; generated at startup when omitted.
- `OXITA_P2P_AUDIT_RETENTION_DAYS`: audit retention in days (default `365`).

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

Response includes the generated opaque `device_id` and a high-entropy `device_token`. The raw token is returned only at enrollment; PostgreSQL stores only its SHA-256 hash. Device records survive signaling-process restarts. Online presence is re-established when endpoints reconnect.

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
- `source_id`: optional for a legacy single-source gateway (defaults to `default`); required to select a configured source on a multi-camera gateway. The VMS must authorize the user for that camera before signing the grant.
- `scopes`: must contain `media:view`
- `exp`: required expiry; keep it short-lived
- `iat`, `jti`: recommended

The P2P service validates signature, issuer, audience, expiry, tenant/device association and `media:view`. The VMS remains the authority for user and camera permissions.

## 6. Create a media session

`POST /v1/sessions`

Authorization: `Bearer <VMS-signed-session-grant>`

Returns a short-lived `session_id`, a one-session `client_token`, expiry and configured ICE server credentials. The device must already be connected. The service sends `session.request` to the device with the authorized `source_id`, which the gateway resolves against its configured source registry.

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

## 8a. Tenant administration and audit

Trusted backend only (enrollment-key authorization):
- `PUT /v1/tenants/{tenantID}/quota` with `device_limit` and `session_limit`.
- `GET /v1/tenants/{tenantID}/usage` for current counts and effective limits.
- `GET /v1/audit/events?tenant_id=...&after_id=...&limit=...` for paginated audit export.
- `GET /v1/audit/verify?tenant_id=...` to verify the retained per-tenant SHA-256 chain.

`GET /metrics` also requires the enrollment key and emits global online-device, active-session and pending-signal gauges in Prometheus text format. Treat the enrollment key as an admin secret; expose these endpoints only to trusted backend/monitoring networks.

## 9. Audit events and tenant quotas

Enrollment, token rotation, revocation and session lifecycle events are appended in the same PostgreSQL transaction as the corresponding device/session mutation. Each tenant has a serialized SHA-256 hash chain; update/delete is blocked by a database trigger except for the configured retention-maintenance transaction. Authenticated export and chain-verification endpoints are available. Legacy events created before hash-chain migration remain unchained. This is tamper-evident application logging, not a substitute for an independently anchored compliance archive.

Device enrollment and active-session creation are serialized per tenant in PostgreSQL and enforce the configured caps. Exceeding a cap returns HTTP 429 with a typed quota error. Trusted administrators can set customer-specific limits with `PUT /v1/tenants/{tenantID}/quota` and inspect usage with `GET /v1/tenants/{tenantID}/usage`; both require the enrollment key and should be called only by the VMS backend.

## 10. Known MVP limitations

- PostgreSQL persists device records, token hashes and session records; online WebSocket presence remains in-memory and requires device reconnect after service restart.
- Multi-instance presence and signaling routing use PostgreSQL leases and a durable at-least-once queue. TURN and external NAT interoperability still require deployment-specific tests.
- Expired sessions are removed by the service and by periodic PostgreSQL cleanup; multi-instance workers are not coordinated.
- Token rotation/revocation is persisted, but no customer-facing device management API or operator audit workflow exists yet.
- The Linux gateway implements RTP-to-WebRTC for H.264/H.265 and selected audio codecs; native firmware and VMS client media integration remain platform-specific.
- No built-in TURN server; coturn must be separately operated.
- No complete production observability/alerting stack or independently anchored audit archive is included.
- WebSocket browser-origin policy and browser authentication need an explicit deployment review.


## 11. Production deployment security

The service now includes per-IP route rate limits, a maximum of four concurrent sessions per device, a bounded pre-client signaling queue, configurable WebSocket origin patterns, security headers and an optional TLS 1.3 listener.

Required production controls:
- Set `DATABASE_URL`, both signing/enrollment secrets, and explicit `OXITA_P2P_ALLOWED_ORIGINS`.
- Use TLS 1.3 directly or terminate TLS at a trusted reverse proxy; expose only HTTPS/WSS to clients.
- Keep PostgreSQL private; use managed backups, encryption at rest, least-privilege credentials and connection limits.
- Operate TURN with authenticated REST credentials, a dedicated realm, TLS certificate and a restricted relay port range.
- Do not expose the enrollment key or session signing key to endpoints or clients.
- Restrict enrollment/revocation to the trusted VMS backend.
- Rate-limit counters, device presence and cross-instance signaling queue are PostgreSQL-backed and shared by replicas.
- Configure trusted proxy behavior explicitly before relying on client IP headers; this service currently uses the direct TCP peer address.
- Add external alerting, SIEM/archive anchoring, secret rotation procedures, database backups and disaster recovery before production.

### Network validation matrix

A deployment is not validated until tested with:
1. Same-LAN peers (no NAT traversal).
2. Different networks behind independent NATs.
3. Symmetric NAT / carrier-grade NAT with TURN relay forced.
4. UDP blocked, forcing TURN/TCP or TURN/TLS.
5. Wi-Fi to cellular handover and temporary packet loss.
6. Device restart, signaling restart and PostgreSQL restart.
7. Expired/revoked tokens and concurrent viewer limits.
8. Sustained multi-camera sessions with CPU, memory, bitrate and TURN bandwidth monitoring.

GitHub CI can exercise loopback and a local TURN relay when enabled; symmetric NAT/CGNAT, public TURN/TCP/TLS, cellular handover and physical cameras require external network/hardware acceptance.


## Multi-instance routing

All signaling instances share PostgreSQL. Device WebSocket connections register a connection-specific lease in `p2p_device_presence`; each instance refreshes its lease while the socket is alive. Session rows record the owning signaling instance. If a viewer request reaches a different instance from the device connection, the service writes a short-lived message to `p2p_signal_queue`; the owning instance claims and forwards it to the local WebSocket. Device-originated offers/ICE are routed back to the session owner in the same way. Queue rows use expiring claims and are retried after worker loss; delivery is at-least-once, not exactly-once. Deploy all replicas behind a WebSocket-capable load balancer and use the same PostgreSQL database. Configure unique instance IDs if operators need stable observability labels.
