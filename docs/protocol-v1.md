# Oxita P2P Protocol — Draft v1

**Status:** Design draft. This is an application-level contract, not a claim that signaling or WebRTC is already implemented. Changes require review and protocol-version updates.

## 1. Principles

- Use stable opaque identifiers; never use a camera IP address as its identity.
- A device identity is distinct from a user identity and a VMS tenant.
- Every session request is authorized by the VMS platform before signaling.
- Signaling messages are bounded, typed, versioned and correlated.
- SDP and ICE data are untrusted input and must be size-limited and validated.
- Never put passwords, private keys, long-lived bearer tokens or camera credentials in signaling payloads.

## 2. Core entities

| Entity | Meaning |
|---|---|
| `tenant_id` | Customer/account boundary, issued by VMS |
| `device_id` | Stable Oxita-assigned opaque device identifier |
| `endpoint_id` | A native camera agent or gateway endpoint |
| `session_id` | Unique identifier for one authorized connection attempt |
| `client_id` | Authenticated VMS client instance |
| `protocol_version` | Version of this contract |
| `capabilities` | Explicitly advertised media/control features |

An IP address, MAC address, serial number or vendor model may be useful metadata, but must not be treated alone as proof of identity.

## 3. Transport

- Device and gateway service connections must use authenticated TLS.
- A persistent WebSocket or equivalent bidirectional channel is a candidate for signaling; final transport selection is an implementation decision.
- WebRTC offer/answer and ICE candidate exchange are the initial media-negotiation model, subject to embedded feasibility.
- STUN assists candidate discovery; TURN provides relay fallback.
- Signaling and media transport are separate concerns.

## 4. Message envelope

All application messages use a versioned envelope:

```json
{
  "protocol": "oxita-p2p",
  "version": 1,
  "type": "session.request",
  "message_id": "opaque-message-id",
  "correlation_id": "opaque-session-id",
  "sent_at": "RFC3339 timestamp",
  "payload": {}
}
```

Receivers must reject unsupported protocol versions, unknown required message types, malformed identifiers, oversized payloads, invalid timestamps where freshness is required, and messages that do not match the authenticated connection identity.

## 5. Initial message families

### Device lifecycle
- `device.register`
- `device.registered`
- `device.heartbeat`
- `device.status`
- `device.capabilities`
- `device.revoke`

### Session lifecycle
- `session.request`
- `session.authorized`
- `session.rejected`
- `session.offer`
- `session.answer`
- `session.ice_candidate`
- `session.connected`
- `session.failed`
- `session.close`

### Control channel
- `control.request`
- `control.ack`
- `control.error`

Control messages are not enabled merely because a media session exists. Each command family requires a separate authorization policy, capability check, audit event and replay protection.

## 6. Session state machine

```mermaid
stateDiagram-v2
  [*] --> Requested
  Requested --> Authorized
  Requested --> Rejected
  Authorized --> Negotiating
  Negotiating --> Connected
  Negotiating --> Failed
  Connected --> Closing
  Failed --> Closing
  Rejected --> Closing
  Closing --> Closed
  Closed --> [*]
```

Terminal states must be idempotent. A duplicate close or failure notification must not resurrect a session. Session tokens must be short-lived, scoped to one session and audience, and revocable.

## 7. Capability model

Capabilities are explicit and negotiated. Examples:

- `media.video`
- `media.audio`
- `media.codec.h264`
- `media.codec.h265`
- `control.ptz`
- `control.network.read`
- `control.network.write`
- `events.motion`
- `recording.local`

Do not infer support from vendor name or model family. Unsupported operations must return a typed error.

## 8. Limits and validation

Implementation must define and test:
- Maximum envelope and SDP sizes.
- Maximum ICE candidate count and candidate length.
- Per-device session and message rate limits.
- Heartbeat interval and offline timeout.
- Session TTL and negotiation timeout.
- Allowed clock skew for time-bound credentials.
- Strict JSON type validation and unknown-field policy.

Exact numeric limits will be set in implementation configuration and tests, not silently assumed in clients.

## 9. Compatibility

- Additive optional fields may be introduced within v1 if older clients safely ignore them.
- Changes to identity, authorization, state transitions or required message semantics require a protocol-version decision.
- Firmware, gateway, VMS and client compatibility must be covered by contract tests.
