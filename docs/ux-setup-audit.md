# BeamDesk First-Run Setup & UX Audit

## 1. Executive Summary

BeamDesk ships as a single self-contained desktop binary with an embedded Progressive Web App (`embed.FS`). Previously, first-time setup assumed terminal familiarity: users launched `./beamdesk` in a shell, read logs to diagnose missing `ffmpeg` or macOS permissions, scanned an ASCII QR code printed to stdout, and passed CLI flags (`--port`, `--fps`, `--tls`, `--relay`, `--share-dir`) to change configuration.

To make BeamDesk accessible without touching a terminal, BeamDesk now separates the experience into two views served from the same embedded SPA:

1. **Desktop Host Control Center (`/host`)** — Opened automatically in the desktop browser on local loopback (`http://127.0.0.1:<port>/host`). Guides the user through preflight checks (FFmpeg, macOS Screen Recording & Accessibility), displays a crisp PNG QR code and 6-digit PIN with live LAN adapter switching, recovers from PIN lockouts in one click, and persists all settings to `config.json`.
2. **Mobile Remote Client (`/`)** — Opened on Android Chrome or iOS Safari by scanning the QR code (`http://<selectedIP>:<port>/?pin=<6-digit-pin>`). Auto-fills the PIN, pairs over REST/WebSocket, streams 60 FPS H.264 desktop video over WebRTC, and provides actionable recovery guidance when Wi-Fi isolation, PIN lockouts, or host capture errors occur.

---

## 2. Dual-View SPA Architecture (`/host` vs `/`)

Both views share a single compiled Vite bundle (`web/index.html` + `web/src/main.ts`) so the Go binary only embeds one static asset tree.

### Route Dispatch & Viewport Modes

| Route Pattern | Target Device | Entrypoint | Viewport & Scroll Behavior |
| :--- | :--- | :--- | :--- |
| `/` | Phone / Tablet (LAN or Relay) | `initMobileClient()` (`#pair-screen` → `#desktop-screen`) | `100dvh`, `overflow: hidden`, touch-action locked on `.video-stage` for trackpad/pinch gestures |
| `/host`, `/host/*` | Desktop Browser (Loopback) | `initHostDashboard()` (`#host-screen` in `web/src/host.ts`) | `html.host-mode, body.host-mode` enables `overflow-y: auto; height: auto; min-height: 100dvh` for multi-card desktop scrolling |

Route detection uses strict segment matching (`pathname === '/host' || pathname.startsWith('/host/')`) so unrelated paths never accidentally trigger host mode.

### Security & Secret Handling Boundary

- **Loopback-only Host Management:** `/api/host/*` endpoints (`status`, `config`, `permissions`, `reset-pin`, `qr.png`) manage local desktop state and are restricted by the agent to loopback requests, whereas mobile clients only interact with `/`, `/api/pair`, `/api/ice`, and `/ws`.
- **Write-Only Secrets:** `GET /api/host/status` never returns `relaySecret` or `turnPass` values—only boolean presence flags (`relaySecretSet`, `turnPassSet`). When saving settings via `POST /api/host/config`:
  - Leaving a secret input blank while `relaySecretSet` / `turnPassSet` is `true` omits both the secret field and its clear flag, preserving the stored credential.
  - Checking the explicit clear option sends `clearRelaySecret: true` or `clearTurnPass: true`.
  - Entering a new value sends the updated secret and supersedes any clear flag.
- **Safe DOM Rendering:** The Host Control Center constructs all dynamic UI nodes with `document.createElement` and `textContent`, preventing DOM injection from interface names, filesystem paths, or error strings.

---

## 3. End-to-End Desktop-to-Phone First-Run Flow

```
Desktop Launch
  └─> Auto-opens http://127.0.0.1:8443/host
        ├─> Step 1: FFmpeg Screen Capture Engine check
        ├─> Step 2: macOS Screen Recording & Accessibility TCC permissions (darwin only)
        └─> Step 3: Select Wi-Fi IP -> Display PNG QR + 6-digit PIN
              │
              ▼  (Scan QR with Phone Camera)
Phone Browser opens http://192.168.1.25:8443/?pin=123456
  └─> PIN pre-filled on #pair-screen -> Tap "Connect"
        ├─> POST /api/pair -> Session token
        ├─> WebSocket /ws?token=... -> SDP Offer / Answer + ICE
        └─> #desktop-screen -> Live H.264 stream + Trackpad / Touch / File Transfer
```

### Progressive Setup Visibility

The **Guided First-Run Checklist Stepper** is rendered prominently whenever any of the following conditions hold:
- `status.firstRun === true` (first launch before user clicks **Mark Setup Complete**),
- `status.preflight.ffmpegFound === false` (capture dependency missing or removed from `PATH`), or
- `status.preflight.os === 'darwin'` and either `screenRecording === 'missing'` or `accessibility === 'missing'`.

Once `firstRun` is marked complete and all preflight checks pass, Steps 1 and 2 collapse into a compact **"System Checks Passed"** bar (expandable on demand) while **Connect Your Phone** (QR code, PIN, Wi-Fi selector, New PIN / Unlock) and **Settings** remain immediately accessible.

---

## 4. Failure Modes & Recovery UX

### 4.1 Missing FFmpeg Capture Engine
- **Symptom (Before Audit):** Desktop logged an `exec: "ffmpeg": executable file not found` error in terminal; phone paired successfully, transitioned to `#desktop-screen`, and showed a silent black screen forever.
- **Desktop Recovery (`/host`):** Step 1 displays an amber action card with the OS-specific `installHint` (e.g., `brew install ffmpeg` on macOS, `winget install Gyan.FFmpeg` on Windows), a 1-click **Copy Command** button that extracts the runnable CLI command, and a **Check Again** button that re-queries `GET /api/host/status` without restarting BeamDesk.
- **Mobile Recovery (`/`):** If pairing occurs while capture fails on the host, WebSocket signaling emits `{ type: "error", code: "capture_failed", error: "..." }`. Instead of leaving a silent black `<video>`, `#desktop-screen` displays an overlay banner over `.video-stage` explaining that screen capture could not start on the computer and directing the user to `/host`, with **Back to Pairing** and **Dismiss** actions.

### 4.2 macOS Screen Recording & Accessibility Permissions (and App Restart Requirement)
- **Symptom:** macOS Transparency, Consent, and Control (TCC) blocks `avfoundation` screen capture without **Screen Recording** permission and blocks `CGEvent` cursor/keyboard injection without **Accessibility** permission. Furthermore, macOS typically requires quitting and reopening an app after toggling Screen Recording before frames are delivered.
- **Desktop Recovery (`/host`):** On `preflight.os === 'darwin'`, Step 2 renders live status badges (`Granted`, `Permission Needed`, `Not Required`) for both **Screen Recording** and **Accessibility**, individual **Grant Access** buttons (`POST /api/host/permissions` with `{ target: "screen_recording" | "accessibility" }`) to trigger the native macOS prompt/System Settings pane, a **Check Again** button, and an explicit plain-English notice that macOS may ask to quit and reopen BeamDesk after enabling Screen Recording.
- **Cross-Platform Behavior:** Step 2 is hidden automatically on Windows and Linux (`preflight.os !== 'darwin'`), renumbering the checklist to a clean 2-step flow.

### 4.3 Multi-NIC, VPN, and Virtual Adapter QR Mismatch
- **Symptom:** Computers running VPN tunnels (`utun`), Docker bridges, WSL/Hyper-V vEthernet, VMware, or dual Ethernet + Wi-Fi interfaces frequently advertise an IP address that the phone cannot route to—or the phone is connected to an isolated Guest Wi-Fi SSID.
- **Desktop Recovery (`/host`):** Step 3 exposes a **Wi-Fi / Network Selector** populated from `status.candidateIPs` (`ip` + `iface`). Selecting a different adapter persists `preferredIP` via `POST /api/host/config` and reloads `/api/host/qr.png?ip=<selectedIP>&t=<timestamp>` with cache-busting so the QR code and `pairURL` update immediately.
- **Mobile Recovery (`/`):**
  - Network-level `fetch` failures (`TypeError`) during `POST /api/pair` are translated from cryptic browser strings (`Failed to fetch` / `Load failed`) into plain-English Wi-Fi reachability advice.
  - `#pair-screen` includes a collapsible **"Trouble connecting?"** checklist covering same-Wi-Fi verification, Guest Wi-Fi AP isolation / VPNs, and switching adapters in the computer's Wi-Fi / Network Selector.

### 4.4 PIN Brute-Force Lockout & Rotation
- **Symptom:** After 5 wrong PIN attempts, the host locks out pairing (`429 Too Many Requests`, `code: "locked_out"`, `remainingAttempts: 0`). Previously, clearing lockout required restarting the binary from the terminal.
- **Mobile Feedback (`/`):**
  - `401 Unauthorized` (`code: "invalid_pin"`) surfaces the exact `remainingAttempts` count so typos are clear before lockout occurs.
  - `429 Too Many Requests` (`code: "locked_out"`) instructs the user to click **New PIN / Unlock** on their computer's BeamDesk Setup page.
- **Desktop Recovery (`/host`):** When `status.lockedOut === true`, Step 3 displays a high-visibility lockout banner and highlights the **New PIN / Unlock** button (`POST /api/host/reset-pin`), which generates a fresh 6-digit PIN, resets the attempt counter, updates `pairURL`, and refreshes the QR code image in place.

### 4.5 Self-Signed TLS vs. HTTP on Home LAN
- **Symptom:** Enabling self-signed HTTPS (`tls: true`) on a private LAN IP (`https://192.168.x.x:8443`) causes mobile Safari and Chrome to show full-screen certificate warnings, and untrusted self-signed roots can silently block PWA manifest fetches or `wss://` upgrades if not explicitly trusted.
- **UX Guidance & Restart Banner (`/host`):**
  - BeamDesk defaults to plain HTTP on local Wi-Fi (`tls: false`), while WebRTC media (`SRTP`) and DataChannels (`DTLS`) remain encrypted end-to-end by the WebRTC specification.
  - The **Self-Signed HTTPS** toggle in Settings includes a plain-English note explaining that standard home Wi-Fi works best with HTTPS off unless specifically required.
  - Because listener changes (`port`, `tls`) and background relay registration (`relayURL`) bind at server startup, `status.restartRequired === true` triggers a persistent top-level banner: *"Restart BeamDesk to apply port, HTTPS, or relay changes"*.
