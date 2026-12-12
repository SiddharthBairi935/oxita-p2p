# Oxita P2P Architecture

**Status:** Proposed architecture, foundation phase. Hardware-dependent implementation choices remain open.

## 1. Design principle

Build one Oxita device and session model with two media endpoints:

1. **Native camera endpoint:** a P2P agent runs inside Oxita-controlled camera firmware.
2. **Gateway endpoint:** an Oxita gateway connects locally to third-party cameras over supported ONVIF/RTSP interfaces and provides remote connectivity.

Both endpoints register as authenticated Oxita-managed devices and are authorized by the VMS platform. They must not create separate identity or permission systems.

## 2. Logical topology

```mermaid
flowchart TB
  VMS[Oxita VMS clients: Web / Desktop / Mobile]
  API[Oxita VMS platform: users, ownership, permissions]
  P2P[Oxita P2P: signaling, sessions, connection lifecycle]
  ICE[STUN / TURN infrastructure]
  CAM[Oxita camera firmware: device agent + encoder]
  GW[Oxita gateway: ONVIF / RTSP adapters + media bridge]
  THIRD[Third-party cameras]

  VMS --> API
  API -->|authorized session request| P2P
  P2P <--> |signaling and ICE coordination| CAM
  P2P <--> |signaling and ICE coordination| GW
  CAM <--> |direct media when possible; TURN fallback| VMS
  GW <--> |direct media when possible; TURN fallback| VMS
  GW <--> THIRD
  CAM <--> ICE
  GW <--> ICE
  VMS <--> ICE
```

Signaling coordinates a session; it is not automatically the video path. Media should travel directly where network conditions permit, otherwise through a TURN relay. Do not assume every NAT/firewall permits direct connectivity.

## 3. Responsibility boundaries

| System | Owns | Must not own |
|---|---|---|
| IP Search desktop/mobile | Local discovery, commissioning, supported network setup, local diagnostics | Cloud user authorization or permanent P2P identity authority |
| Camera firmware | Device identity material, secure device agent, encoder/media source, local camera control | VMS user accounts |
| Oxita gateway | Local camera adapters, secure gateway identity, media ingestion/forwarding | Third-party camera firmware changes |
| Oxita P2P | Protocol, signaling, session coordination, ICE/TURN integration, connection lifecycle | VMS user/password database or recording catalogue |
| VMS platform | Users, roles, device ownership, access policy, session authorization, recording policy | Low-level ICE implementation |
| VMS clients | UI, SDK integration, media rendering and user interactions | Trust decisions based only on client-supplied device IDs |

## 4. Connection lifecycle

1. A camera or gateway is commissioned locally.
2. A trusted enrollment flow associates a device identity with the customer's Oxita tenant.
3. The device authenticates to Oxita services over an outbound secure connection.
4. The device reports health and supported capabilities.
5. A user requests a camera session in a VMS client.
6. VMS validates tenant ownership, role, camera permissions and session policy.
7. P2P coordinates the authorized session and exchanges offer/answer and ICE candidates.
8. ICE attempts a direct path; TURN is used when direct connectivity cannot be established.
9. The client and endpoint exchange media/control only for the authorized session.
10. Session close, revocation, device offline or timeout terminates access.

## 5. Media and recording separation

P2P is a transport/connectivity capability, not a recording system.

- Live view may use a direct WebRTC media path or TURN relay.
- Recording remains a VMS/recorder responsibility.
- Playback comes from the configured recording/storage service.
- A gateway may ingest RTSP and packetize/bridge media; transcoding should be avoided unless required by codec compatibility.
- Multi-viewer fan-out may require an SFU, recorder or media gateway. Do not assume one camera uplink can serve unlimited direct peers.

## 6. Hardware-dependent decisions

The native camera agent is blocked on SoC/SDK discovery. Record and evaluate:

- CPU architecture and supported compiler/toolchain.
- OS/RTOS and libc/runtime availability.
- RAM, flash and CPU headroom.
- Hardware encoder, codec profiles, RTP access and zero-copy capabilities.
- UDP socket, TLS, certificate and time support.
- Vendor SDK restrictions, binary compatibility and licensing.
- Secure boot, protected key storage and firmware update mechanism.

Only after this evaluation should the team choose between Pion, libdatachannel, a vendor WebRTC stack, or a smaller custom transport. A desktop/Linux success is not proof that an embedded target can run the same stack.

## 7. Deployment model

Keep the services separable:

- VMS platform and P2P signaling can be deployed together initially but retain independent APIs and ownership.
- STUN/TURN should be separately configurable and observable.
- TURN capacity and bandwidth must be measured because relayed video can dominate operating cost.
- Support a future customer-hosted deployment without changing device identity or session semantics.

## 8. Integration order

1. Freeze protocol and identity contracts.
2. Build and test signaling/session service.
3. Build and test a Linux gateway path using an RTSP test source and a real ONVIF camera.
4. Integrate VMS authorization.
5. Integrate a client SDK and prove end-to-end live view.
6. Test direct and TURN-relayed paths across different networks.
7. Evaluate target SoC/SDK and implement native firmware agent.
8. Add multi-viewer, recording, reconnect, revocation and security hardening.


## 9. First Linux gateway implementation

The `gateway/` Go agent is a Linux endpoint that connects outbound to the signaling service, reconnects with bounded exponential backoff, receives authorized session requests, opens the configured local RTSP source, and forwards H.264 RTP packets into a Pion WebRTC video track. It exchanges SDP and ICE over the authenticated device signaling socket.

Current constraints:
- One RTSP source URL per gateway process; multi-camera routing and per-camera session mapping are not implemented yet.
- H.264 video only. H.265 requires an explicit transcode path or an endpoint/client codec intersection; no silent codec conversion is attempted.
- Audio is not bridged yet.
- The RTSP source must be reachable from the gateway's LAN. Credentials must be supplied through a protected deployment secret mechanism; do not commit them or put them in logs.
- WebRTC/ICE code has CI build and unit coverage but still needs a real RTSP camera, remote client, direct-NAT and TURN-relay integration tests.
- The gateway container is an optional Compose profile named `gateway`; it must be enrolled first and configured with a device ID/token and RTSP source.
