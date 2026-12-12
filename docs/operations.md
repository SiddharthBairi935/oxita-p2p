# P2P deployment and operations

## Prepare production TLS and TURN

Before starting the production Compose stack:

1. Copy the coturn template: `cp deploy/coturn/turnserver.conf.example deploy/coturn/turnserver.conf`.
2. Replace its shared secret with the exact value in `OXITA_P2P_TURN_SHARED_SECRET`, and set the public TURN realm/server name.
3. Ensure `TLS_CERT_DIR` contains `fullchain.pem` and `privkey.pem`; the certificate must cover the P2P and TURN DNS names.
4. Keep the populated `.env` and `turnserver.conf` out of Git.

## Multi-instance signaling

All signaling replicas must share one PostgreSQL database. The production Compose stack places Caddy in front of the signaling service. Caddy cookie affinity reduces cross-instance hops, but correctness does not depend on it: viewer WebSockets can attach to any replica and the service updates the client route in PostgreSQL.

Scale the signaling API without publishing each replica's port:

```bash
docker compose --env-file .env -f deploy/docker-compose.prod.yml up -d --scale signaling=3
```

Keep the Caddy proxy on the public TLS endpoint. If replacing Caddy with a managed load balancer, enable WebSocket support. Sticky-session/cookie affinity is optional and can reduce queue hops.

Each process generates a unique instance ID by default. All replicas must use the same enrollment/session-signing secrets and shared PostgreSQL. The PostgreSQL signal queue provides at-least-once delivery: a worker crash after forwarding but before acknowledgement can cause a duplicate message.

## Metrics and administration

- GET /metrics: enrollment-key protected Prometheus gauges for online devices, active sessions and pending signaling messages.
- PUT /v1/tenants/{tenantID}/quota: set per-customer device/session limits.
- GET /v1/tenants/{tenantID}/usage: inspect usage and effective limits.
- GET /v1/audit/events: paginated tenant audit export.
- GET /v1/audit/verify: verify the retained tenant hash chain.

These endpoints are privileged backend/monitoring operations. Never expose the enrollment key to a camera, gateway, browser or mobile app.

## Audit retention and trust

Audit events are inserted in the same transaction as device enrollment, token rotation, revocation and session lifecycle mutations. Per-tenant SHA-256 chains are serialized with a PostgreSQL advisory lock. Database triggers reject update/delete except for the retention-maintenance transaction. The service prunes rows older than OXITA_P2P_AUDIT_RETENTION_DAYS (default 365).

This is tamper-evident application logging, not an independently anchored legal/compliance archive. Export events to a separately controlled immutable store if regulatory evidence is required. Events created before hash-chain migration are legacy unchained rows.

## Media and gateway capacity

The gateway forwards H.264/H.265 RTP and Opus/G.711/G.722 audio where supported by both camera and VMS client. It does not transcode. H.265 WebRTC support varies by browser/device; test the actual VMS client fleet. Defaults are eight active sessions per gateway and four sessions per source. Adjust OXITA_GATEWAY_MAX_CONCURRENT_SESSIONS and OXITA_GATEWAY_MAX_CONCURRENT_PER_SOURCE after sustained load tests.

## Network acceptance checklist

CI includes relay-only local coturn tests over UDP, TCP and TLS transports. Before production, validate on actual customer networks:
- direct same-LAN and independent NAT paths;
- symmetric NAT and CGNAT with TURN relay;
- TURN/UDP, TURN/TCP and TURN/TLS on port 5349;
- UDP-blocked enterprise networks;
- Wi-Fi/cellular handover and temporary packet loss;
- camera/gateway, signaling and PostgreSQL restarts;
- sustained multi-camera streams with CPU, RAM, bitrate, packet loss and TURN bandwidth metrics.

These network conditions cannot be fully reproduced by a GitHub-hosted unit-test runner.

## Native camera port

See firmware/README.md and firmware/include/oxita_p2p_agent.h. The repository provides a C ABI contract and compile smoke test, not a working SoC agent. Complete the adapter only after selecting the target SoC/vendor SDK and confirming secure storage, TLS/WebSocket and encoder RTP APIs.
