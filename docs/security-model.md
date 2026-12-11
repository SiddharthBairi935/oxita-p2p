# Oxita P2P Security Model

**Status:** Requirements for implementation. This document is not a security certification.

## 1. Trust boundaries

- VMS users authenticate to the VMS platform.
- Devices and gateways authenticate as devices, not as users.
- P2P signaling is not an authority for tenant ownership or user permissions.
- VMS authorizes each session; P2P enforces the resulting scoped authorization.
- Clients must not be trusted to assert that a user may access a device.
- Third-party camera credentials remain local to the gateway/credential store and must not be copied into signaling messages.

## 2. Device identity and provisioning

- Each device/gateway must have a unique cryptographic identity.
- Do not ship a universal private key, shared fleet password or hard-coded default credential.
- Enrollment must be explicit and bound to a tenant/device claim.
- Enrollment tokens must be short-lived, single-use where feasible, scoped and auditable.
- Store private keys using hardware-backed storage when available; otherwise use the strongest platform-provided protected storage.
- Support device revocation and credential rotation.
- A factory reset must not silently preserve a prior tenant's cloud ownership.

## 3. Transport and session security

- Use TLS for service connections and authenticate both endpoints where feasible.
- Use short-lived, audience-bound session authorization artifacts.
- Bind session messages to authenticated device, client, tenant and session identities.
- Apply replay protection, sequence/correlation checks, expiry and rate limits.
- Do not expose unauthenticated camera control through a data channel.
- Use WebRTC's media security mechanisms; validate the selected implementation and configuration rather than assuming encryption is configured correctly.
- TURN credentials must be temporary and scoped; never commit static production TURN secrets.

## 4. Authorization

VMS must check, at minimum:
- authenticated user and tenant;
- device ownership/assignment;
- role and camera-level permissions;
- requested operation (view, audio, PTZ, configuration, playback);
- device capabilities and policy;
- session limits and account/device status.

A successful live-view authorization must not automatically authorize network reconfiguration, reboot, firmware update or credential changes.

## 5. Gateway security

- Gateway identity is independent from the cameras it manages.
- Camera credentials must be encrypted at rest and access-controlled.
- Restrict gateway egress and local network access where practical.
- Validate camera endpoints to reduce SSRF and network pivot risks.
- Never scan arbitrary remote address ranges through a gateway.
- Log camera identity and operation outcomes, but redact passwords, tokens and key material.

## 6. Operational controls

- Structured audit events for enrollment, session grant/deny, control actions, revocation and credential rotation.
- No secrets in source code, logs, crash reports or CI artifacts.
- Dependency and container scanning before deployment.
- Secure defaults, explicit configuration, bounded payloads and denial of unknown commands.
- Document incident response and key-compromise recovery before production.

## 7. Required security tests

- Invalid, expired, replayed and wrong-audience tokens.
- Cross-tenant device/session access attempts.
- Revoked device and revoked user sessions.
- Spoofed device IDs and mismatched authenticated identities.
- Oversized/malformed JSON, SDP and ICE inputs.
- Unauthorized control messages over an otherwise valid media session.
- Gateway endpoint abuse and credential leakage checks.
- TURN credential expiry and misuse.
