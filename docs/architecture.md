# BeamDesk Architecture

BeamDesk is a cross-platform remote desktop application that lets you view and control a **macOS** or **Windows** computer from an **Android** phone or **iPhone** using a Mobile Web App / PWA.

- **Local Wi-Fi / LAN mode (default):** Direct low-latency peer-to-peer WebRTC connection over your local network (or VPN such as Tailscale) with zero external servers required.
- **Internet mode (optional):** Connects through a lightweight, self-hostable WebSocket signaling relay (`relay/`) paired with WebRTC STUN/TURN servers.

## Modules

The repository is organized into three modules:

### 1. `agent/` — Desktop Agent (Go for macOS & Windows)

- **Embedded HTTP/HTTPS + PWA Server (`agent/internal/server`):**
  - Serves the compiled `web/` PWA directly from the binary.
  - Provides a local `/host` setup dashboard where you can view the pairing QR code and 6-digit PIN, manage settings (saved locally in `config.json`), and inspect connection status.
  - Supports optional TLS (`BEAMDESK_TLS`) with an auto-generated self-signed ECDSA certificate or plain HTTP on LAN.
- **Pairing & Session Auth (`agent/internal/auth`):**
  - Generates a 6-digit pairing PIN on startup and exchanges it for a random 256-bit session bearer token via `POST /api/pair` (rate-limited after 5 failed attempts). Tokens remain valid for the lifetime of the running agent process.
  - WebSocket signaling requires a valid session token.
- **WebRTC Engine (`agent/internal/rtc`, powered by `pion/webrtc/v4`):**
  - **Video Track:** Streams H.264 Constrained Baseline (`profile-level-id=42e01f`) for hardware-accelerated decoding on iOS Safari and Android Chrome.
  - **DataChannel (`input`):** Receives compact JSON input events (mouse movement, clicks, scroll deltas, and keyboard events) from the mobile client.
- **OS Abstraction Layer (`agent/internal/capture` & `agent/internal/input`):**
  - **`VideoSource`:** Captures the active display and emits H.264 Annex-B NAL units (using `ffmpeg` with `avfoundation` on macOS and `ddagrab`/`gdigrab` on Windows, with `-profile:v baseline -tune zerolatency`).
  - **`InputInjector`:** Maps normalized coordinates `(x, y ∈ [0, 1])` to active display pixels and injects mouse, scroll, and keyboard events via `CGEvent` (macOS) and `SendInput` (Windows).
- **File Transfer (`agent/internal/files`):**
  - Handles bidirectional file browsing, downloads, and uploads scoped to the configured share directory (`BEAMDESK_SHARE_DIR`).

### 2. `web/` — Mobile PWA (TypeScript + Vite)

- **Pairing & Host Setup:**
  - Mobile pairing screen with host/PIN entry or automatic fill from the QR code URL.
  - Local `/host` dashboard for configuring the desktop agent without editing config files.
- **Remote Canvas & Touch Input (`web/src/gestures.ts`, `web/src/zoom.ts`):**
  - Renders the live WebRTC stream in `<video playsinline autoplay muted>`.
  - Supports **touch** and **trackpad** interaction modes:
    - Single tap → Left click
    - Two-finger tap → Right click
    - One-finger drag → Cursor move or left-button drag
    - Two-finger vertical drag → Scroll wheel
    - Pinch → Client-side viewport zoom and pan
- **Controls & HUD:**
  - Soft keyboard toggle, sticky modifier bar (`Ctrl`, `Cmd`/`Win`, `Alt`, `Esc`, `Tab`), and a live connection HUD (FPS and RTT).
- **File Transfer (`web/src/files.ts`):**
  - Mobile UI for uploading files to and downloading files from the desktop's shared directory.
- **PWA (`web/public/manifest.json`, `web/public/icon.svg`):**
  - Installable to the home screen on Android Chrome and iOS Safari.

### 3. `relay/` — Optional Internet Signaling Relay (Go)

- Lightweight WebSocket room-based relay that forwards SDP offers/answers and ICE candidates between the desktop agent and mobile client when connecting outside the local network.
- Optionally serves the static `web/` bundle (`WEB_DIR`) and provides STUN/TURN ICE server configuration (`/api/ice`); `RELAY_SECRET` restricts room creation on `/ws` (via `X-Relay-Secret` header or `?secret=`).

## Connection Data Flow

1. Start the desktop agent on macOS or Windows. It starts the local server, generates a 6-digit PIN, and opens or displays the `/host` dashboard with a QR code.
2. Open the URL on Android Chrome or iOS Safari (or scan the QR code) and enter the PIN.
3. The mobile client calls `POST /api/pair` with the PIN and receives a session token.
4. The client opens a WebSocket connection (`WS`/`WSS`), creates an `RTCPeerConnection` with an `input` DataChannel, and sends an SDP Offer.
5. The agent validates the token, creates its `pion/webrtc` PeerConnection, attaches the H.264 video track and `input` DataChannel handler, and replies with an SDP Answer while trickling ICE candidates.
6. Once connected, H.264 video frames stream to the mobile `<video>` element and touch/keyboard events flow over the DataChannel to `InputInjector`.

## Platform Permissions & Security

- **macOS:** Requires **Screen Recording** and **Accessibility** permissions in System Settings so the agent can capture the display and inject input events.
- **Windows:** Standard `SendInput` works for regular applications; interacting with elevated (UAC) windows requires running the agent as Administrator.
- **Security:**
  - Constant-time PIN verification with brute-force lockout on repeated failures.
  - WebRTC DTLS-SRTP encryption by default for all media and DataChannel traffic.
  - Session bearer tokens are valid only for the active agent process run.

## Testing

- **Go unit tests (`agent/`, `relay/`):** PIN generation/verification and rate limiting, signaling message routing, normalized `(x, y)` coordinate clamping/scaling, input event deserialization, and file transfer handling.
- **TypeScript unit tests (`web/`):** Touch gesture recognizer state machine and viewport zoom/pan math.
