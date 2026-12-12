# Oxita P2P

Oxita's shared connectivity layer for native Oxita cameras, third-party camera gateways, and Oxita VMS clients.

## Status

**Advanced development milestone — not yet production-certified.** The repository now contains a first authenticated signaling-service slice, but it is not yet a complete camera-to-VMS P2P video system.

## Architecture

One shared device/session model supports:
- **Native camera endpoint:** P2P agent integrated into Oxita-controlled camera firmware after SoC/SDK evaluation.
- **Gateway endpoint:** Linux gateway connects locally to supported third-party ONVIF/RTSP cameras and provides remote connectivity.
- **VMS clients:** web, desktop and mobile clients request authorized sessions through the VMS platform.

See [architecture](docs/architecture.md), [protocol draft](docs/protocol-v1.md), [security model](docs/security-model.md), and [signaling API](docs/signaling-api.md).

## Implemented in this branch

- [x] Native-camera and gateway architecture.
- [x] Draft versioned device/session message contract.
- [x] Security and trust-boundary requirements.
- [x] Go HTTP service with health/readiness endpoints.
- [x] Authenticated device enrollment endpoint; raw device token is returned once and only its hash is stored.
- [x] Authenticated device WebSocket connection.
- [x] VMS-signed HS256 session-grant validation (issuer, audience, expiry, tenant/device and `media:view` scope).
- [x] Short-lived session creation and client token.
- [x] WebSocket signaling relay for offer/answer/ICE and session lifecycle messages.
- [x] Optional STUN configuration and coturn REST shared-secret credential generation.
- [x] PostgreSQL-backed device registry and session records, automatic initial schema creation, token rotation/revocation persistence, and expiry cleanup.
- [x] Linux gateway agent foundation: reconnecting authenticated endpoint, RTSP H.264/H.265 video and Opus/G.711/G.722 audio RTP forwarding, Pion WebRTC offer/answer and ICE signaling, per-session multi-camera source routing, bounded concurrency and container build.
- [x] Initial security hardening: route/IP rate limits, per-device concurrent-session cap, WebSocket origin allowlist, durable cross-instance signaling queue, direction-specific signaling message allowlists, active peer teardown on expiry/revocation/token rotation, transactional hash-chained audit, tenant quotas, metrics and security headers.
- [x] Go SDK helpers for authenticated device and VMS client signaling connections.
- [x] Unit tests, Go race test/vet/build CI, non-root container and local coturn compose example.

## Important MVP limitations

- PostgreSQL persists device credentials, active session authorization, device/client presence leases and cross-instance signaling queues. Viewer WebSockets can attach to any replica; the service hydrates session state and routes messages to the active client instance.
- Device presence uses PostgreSQL connection leases; signaling messages are routed between instances through a durable PostgreSQL queue with short claims and retry-on-lease-expiry. Every signaling instance must use the same PostgreSQL database. Queue delivery is at-least-once, so endpoints must tolerate a retried message after an instance crash. Configure a unique `OXITA_P2P_INSTANCE_ID` per process, or let the service generate one. Device enrollment, token rotation, revocation and session lifecycle events are appended atomically with their database mutations to per-tenant hash chains. Audit rows are append-only, can be verified/exported through authenticated APIs and are pruned by configured retention. The quota defaults are 1,000 devices and 100 active sessions per tenant; configure them with `OXITA_P2P_TENANT_MAX_DEVICES` and `OXITA_P2P_TENANT_MAX_SESSIONS`.
- The signaling relay does not carry video itself. The Linux gateway bridges H.264/H.265 RTP video and Opus/G.711/G.722 audio into WebRTC without transcoding when codecs are compatible. H.265 support depends on the VMS client browser/device supporting H.265 WebRTC. Gateway concurrency is bounded globally and per camera. A gateway can route multiple configured RTSP cameras by `source_id` from the VMS grant.
- coturn is deployed as a separate service in both development and production Compose stacks.
- Native firmware integration still requires a target SoC/SDK/OS/encoder adapter and physical board validation. CI exercises local TURN/UDP, TURN/TCP and TURN/TLS relay-only connections. Physical camera, symmetric-NAT/CGNAT and network-handover acceptance tests must still be run in the target networks; CI cannot prove those conditions.

## Run locally

Set environment variables from `deploy/.env.example` (use unique random values; never commit actual secrets), then:

```bash
docker compose --env-file deploy/.env -f deploy/docker-compose.dev.yml up --build
```

For local Go tests:

```bash
cd signaling-server
go mod tidy
go test -race ./...
go vet ./...
go build ./cmd/signaling
```

## Production deployment

The production Compose file runs PostgreSQL, a Caddy TLS/WebSocket proxy, the signaling API and coturn. Caddy uses cookie affinity to reduce cross-instance hops. It is not required for correctness: the service supports viewer WebSocket attachment on a different replica through PostgreSQL session hydration and message routing. The signaling service can be scaled behind Caddy with `--scale signaling=3`. To include an enrolled Linux RTSP gateway, populate the gateway values in `deploy/.env.prod.example` in a protected `.env` file and start the optional profile:

```bash
docker compose --env-file .env -f deploy/docker-compose.prod.yml up -d --build
# Scale the signaling service behind the Caddy WebSocket/TLS proxy:
docker compose --env-file .env -f deploy/docker-compose.prod.yml up -d --scale signaling=3
docker compose --profile gateway --env-file .env -f deploy/docker-compose.prod.yml up -d --build
```

The gateway uses the public HTTPS signaling URL so it validates the deployed TLS certificate. Keep its device token and RTSP credentials in a protected secret store; never commit the populated environment file. The gateway profile is optional and must be enrolled before it can connect.

## Repository boundaries

- **oxita-p2p:** common protocol, signaling, ICE/TURN integration and gateway/P2P SDK contracts.
- **camera-ip-search / Cameraipsearchmobile:** local discovery, commissioning and supported network configuration. P2P is optional after commissioning.
- **cameraipfirmware:** native endpoint agent and encoder integration, gated on hardware/SDK validation.
- **oxita-vms-platform:** users, roles, tenant ownership, device registry and session authorization.
- **oxita-vms-desktop / oxita-vms-mobile:** user experience, media rendering and client SDK integration.

## Non-goals

- Replacing local camera discovery in IP Search.
- Assuming all third-party cameras can run Oxita firmware.
- Guessing undocumented vendor commands.
- Choosing an embedded WebRTC stack before the SoC/SDK and encoder are known.
