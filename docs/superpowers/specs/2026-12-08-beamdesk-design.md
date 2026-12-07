# BeamDesk — Design Specification

**Date:** 2026-12-08
**Status:** Approved for planning

## 1. Overview

BeamDesk is a cross-platform remote desktop application that lets a user view and control a **macOS** or **Windows** computer from an **Android** phone or **iPhone** using a Mobile Web App / PWA.

- **Primary mode:** Direct low-latency connection over LAN / Wi-Fi (or VPN such as Tailscale) with zero external servers required.
- **Internet mode:** Extensible via a swappable signaling interface and WebRTC STUN/TURN configuration so the same agent and PWA can connect over the internet.

## 2. Architecture

The monorepo contains three modules:

1. **`agent/` (Go binary for macOS & Windows)**
   - **Embedded HTTPS + PWA Server (`net/http` + `embed.FS`):** Serves the compiled `web/` PWA over local HTTPS (using an auto-generated self-signed ECDSA TLS certificate) and prints a QR code + 6-digit pairing PIN in the terminal.
   - **Pairing & Session Auth:** Exchanges the 6-digit PIN for a short-lived HMAC/random bearer token (rate-limited after 5 failed attempts). WebSocket signaling requires a valid session token.
   - **Signaling Transport (`SignalingClient` interface):** Exchanges WebRTC SDP offers/answers and ICE candidates over WebSocket. Local LAN mode uses the embedded WebSocket endpoint; internet mode connects to `relay/`.
   - **WebRTC Engine (`pion/webrtc/v4`):**
     - **Video Track:** H.264 Constrained Baseline (`profile-level-id=42e01f`) for hardware decoding on both iOS Safari and Android Chrome.
     - **DataChannel (`input`):** Receives compact JSON input events from the mobile client.
   - **OS Abstraction Layer (`_darwin.go`, `_windows.go`):**
     - **`VideoSource` interface:** Captures the active display and emits H.264 Annex-B NAL units. Phase 1 uses `ffmpeg` (`avfoundation` on macOS, `ddagrab`/`gdigrab` on Windows) with `-profile:v baseline -tune zerolatency` behind `VideoSource` so native ScreenCaptureKit/DXGI backends can be swapped in later without changing the WebRTC layer.
     - **`InputInjector` interface:** Maps normalized coordinates `(x, y ∈ [0, 1])` to active display pixels and injects mouse moves, clicks, wheel/scroll deltas, and keyboard events via `CGEvent` (macOS) and `SendInput` (Windows).

2. **`web/` (Mobile PWA — TypeScript + Vite)**
   - **Pairing Screen:** Enter host/PIN or auto-fill from QR URL.
   - **Remote Canvas/Video:** `<video playsinline autoplay muted>` with touch-to-mouse gesture mapping:
     - Single tap → Left click
     - Two-finger tap → Right click
     - One-finger drag → Cursor move / left-button drag toggle
     - Two-finger vertical drag → Scroll wheel
     - Pinch → Client-side viewport zoom/pan
   - **Controls:** Soft keyboard toggle, sticky modifier bar (`Ctrl`, `Cmd`/`Win`, `Alt`, `Esc`, `Tab`), and a live connection HUD (FPS, RTT, bitrate).
   - **PWA:** `manifest.json` + service worker for home-screen installation on Android Chrome and iOS Safari.

3. **`relay/` (Optional Go Signaling Server)**
   - Lightweight WebSocket room-based relay that forwards SDP/ICE messages between an agent and a phone when operating outside the local network (paired with STUN/TURN).

## 3. Data Flow

1. User starts `beamdesk` on Mac or Windows; agent generates a 6-digit PIN, starts the HTTPS server, and prints the URL + QR code.
2. User opens the URL on Android Chrome or iOS Safari and enters the PIN (or scans the QR code).
3. Client calls `POST /api/pair` with the PIN → receives a session token.
4. Client opens `WSS /ws?token=...`, creates an `RTCPeerConnection` + `input` DataChannel, and sends an SDP Offer.
5. Agent validates the token, creates a `pion/webrtc` PeerConnection, attaches the H.264 video track + `input` DataChannel handler, and replies with an SDP Answer; ICE candidates are trickled over WebSocket.
6. Once connected, H.264 frames stream to `<video>` and touch/keyboard events flow over the DataChannel to `InputInjector`.

## 4. Platform Permissions & Security

- **macOS:** Requires **Screen Recording** and **Accessibility** permissions in System Settings. Agent detects missing permissions on startup and prints clear instructions.
- **Windows:** Standard `SendInput` works for normal applications; elevated (UAC) windows require running the agent as Administrator.
- **Security:**
  - Constant-time PIN comparison + brute-force lockout (5 attempts).
  - WebRTC DTLS-SRTP encryption by default for all media and DataChannel traffic.
  - Session tokens scoped to the active run.

## 5. Testing Strategy

- **Go unit tests:** PIN generation/verification & rate limiting, signaling message routing, normalized `(x, y)` coordinate clamping/scaling, and input event deserialization.
- **TypeScript unit tests:** Touch gesture recognizer state machine and coordinate normalization.
- **Manual E2E verification:** Android Chrome → macOS, iOS Safari → macOS, and Windows host checks.
