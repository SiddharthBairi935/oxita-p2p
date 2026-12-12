# Native camera integration contract

This directory defines the portable boundary between Oxita P2P and a future camera firmware port.

## Included

- A versioned C ABI contract for secure credential storage, TLS WebSocket transport, random bytes, monotonic time and encoder RTP callbacks.
- Codec identifiers for H.264/H.265 and Opus/G.711/G.722.
- A compile-only header smoke test in CI.

## Important limitation

This is not a firmware agent implementation and it does not claim to connect to a camera. The opaque agent functions require a target-specific implementation. That implementation cannot be completed or validated without the camera SoC, vendor SDK, RTOS/Linux environment, encoder API, TLS/WebSocket facilities and secure key-storage mechanism.

## Required hardware-port sequence

1. Record SoC model/revision, CPU architecture, RAM/flash budget and SDK version.
2. Implement secure storage and device identity provisioning; never embed a fleet-wide token.
3. Implement TLS WebSocket with certificate validation and reconnect/backoff.
4. Bind the encoder callback to the RTP packet contract without unnecessary frame-buffer copies.
5. Implement the device-side WebRTC/ICE stack supported by the SoC or vendor SDK. The C ABI above is not itself a WebRTC implementation.
6. Run codec, bitrate, CPU/RAM, packet-loss, reconnect, token-rotation and secure-boot tests on the physical board.
7. Verify TURN relay and cross-network connectivity against the deployed VMS client.

Do not mark native-camera support production-ready until the hardware adapter and end-to-end tests are in place.
