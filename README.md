# Oxita P2P

Oxita's shared connectivity layer for native Oxita cameras, third-party camera gateways, and Oxita VMS clients.

## Project status

**Foundation phase — not production-ready.** This repository defines the architecture and protocol direction and starts a small Go service foundation. It does not yet provide device registration, signaling, WebRTC media, TURN deployment, firmware integration, or production authentication.

## Goals

- One versioned device/session protocol shared by firmware, gateways, VMS and client applications.
- Native P2P for Oxita-controlled camera firmware when the SoC/SDK supports it.
- Gateway-mediated remote access for third-party ONVIF/RTSP cameras.
- Direct connectivity when possible, with TURN relay fallback.
- VMS-owned users, permissions, device ownership and session authorization.
- Secure provisioning, revocation, credential rotation and auditable lifecycle events.

## Architecture

See [docs/architecture.md](docs/architecture.md), [docs/protocol-v1.md](docs/protocol-v1.md), and [docs/security-model.md](docs/security-model.md).

## Repository boundaries

- **oxita-p2p:** shared protocol, signaling, connectivity services and reusable integration contracts.
- **camera-ip-search / Cameraipsearchmobile:** local discovery, commissioning and supported network configuration. P2P is optional after commissioning, not a prerequisite for discovery.
- **cameraipfirmware:** native device agent and media-source integration, gated on confirmed SoC/SDK.
- **oxita-vms-platform:** user identity, permissions, device registry and authorization decisions.
- **oxita-vms-desktop / oxita-vms-mobile / web client:** user experience and P2P client integration.
- **Gateway:** local ONVIF/RTSP ingestion for cameras whose firmware Oxita does not control.

## Current implementation

- [x] Repository architecture and dependency boundaries documented.
- [x] Draft protocol envelope and session lifecycle documented.
- [x] Security requirements documented.
- [x] Go HTTP service health/readiness foundation.
- [ ] Authenticated device enrollment and registry integration.
- [ ] Signaling transport and session negotiation.
- [ ] ICE/STUN/TURN integration and deployment.
- [ ] Third-party RTSP gateway media path.
- [ ] Native firmware P2P agent (SoC/SDK evaluation required).
- [ ] C++ and Dart client SDK integrations.
- [ ] End-to-end, NAT and hardware interoperability testing.

## Development

The initial service uses the Go standard library only.

```bash
cd signaling-server
go test ./...
go run ./cmd/signaling
```

The service exposes:
- `GET /healthz` — process health.
- `GET /readyz` — readiness of this initial service skeleton.

These endpoints do **not** indicate that P2P signaling or media is implemented.

## Non-goals

- Replacing the existing camera discovery protocol in IP Search.
- Assuming every third-party camera can run Oxita firmware.
- Inventing undocumented CP PLUS, Prama, Hikvision or other vendor commands.
- Selecting an embedded WebRTC implementation before the target SoC, SDK, OS, memory and encoder capabilities are known.

## Security

Never commit camera passwords, private keys, production tokens, TURN credentials or customer configuration. Review [docs/security-model.md](docs/security-model.md) before implementing enrollment or remote commands.
