# BeamDesk

![Go](https://img.shields.io/badge/Go-1.24+-00ADD8?style=flat-square&logo=go&logoColor=white)
![TypeScript](https://img.shields.io/badge/TypeScript-5.x-3178C6?style=flat-square&logo=typescript&logoColor=white)
![Host](https://img.shields.io/badge/Host-macOS%20%7C%20Windows-111827?style=flat-square)
![Client](https://img.shields.io/badge/Client-Android%20%7C%20iOS%20Browser-16a34a?style=flat-square)

**View and control your Mac or Windows computer from your Android phone or iPhone in any mobile browser**—with no mobile app install, no account, and no cloud subscription required.

---

## Quick Start in 3 Steps (No Coding Required)

1. **Download & Open**  
   Grab the latest `BeamDesk-macOS` or `BeamDesk-Windows` `.zip` from **Releases**, unzip it, and double-click **BeamDesk**:
   - **Mac:** `BeamDesk.app` or `Start BeamDesk.command`
   - **Windows:** `Start BeamDesk.bat`

2. **Quick 1-Minute Computer Check**  
   BeamDesk automatically opens a local setup & pairing page in your browser (`http://127.0.0.1:8443/host`). Make sure your computer and phone are on the **same Wi-Fi network**, then follow the green checklist for:
   - **FFmpeg:** Run `Install-FFmpeg.bat` on Windows, or run `brew install ffmpeg` on Mac (using [Homebrew](https://brew.sh)).
   - **Mac Permissions:** When launched via `BeamDesk.app` or `Start BeamDesk.command`, keep the Terminal window open (`Control+C` stops sharing) and grant **Terminal** (or BeamDesk if run directly) **Screen Recording** and **Accessibility** permissions when prompted.

3. **Scan & Control**  
   Point your phone's camera at the QR code on screen, open the link in **Chrome** (Android) or **Safari** (iPhone), and tap **Connect**.  
   *Tip: You can also add the page to your phone's Home Screen so it launches like a full-screen app!*

---

## Mobile Controls & File Sharing Cheat Sheet

| Feature | How It Works |
| :--- | :--- |
| **Trackpad Mode (`TP`)** | Default mode. Slide 1 finger to move the cursor, tap to left-click, long-press or 2-finger tap to right-click, and tap-then-slide to drag or select text. |
| **Touch Mode (`Touch`)** | Switch with the `TP` / `Touch` pill in the top bar (or inside the `⋯` menu). Tap anywhere on the screen to click directly at that spot. |
| **Pinch-to-Zoom (`1x–4x`)** | Pinch with 2 fingers to zoom in on small text or buttons, slide with 2 fingers to pan around, and tap the `1.0x` pill to reset zoom. |
| **Rotate `90°`** | Open the `⋯` menu and tap **Rotate 90°** for a full-screen landscape view—even if your phone's rotation lock is turned on. |
| **1-Handed Scroll Strip** | Drag up or down along the right-edge scroll strip (`⇕`) to scroll smoothly at any zoom level with one hand. |
| **Keyboard & Shortcut Bar** | Tap `⌨` to type with your phone's keyboard and use quick shortcut keys: `Esc`, `Tab`, `Ctrl`, `Cmd`, `Alt`, and Arrow keys. |
| **File Transfer** | Open `⋯` → **Files** to send photos or documents to your computer, or download files from your computer's Shared Files Folder (`~/Downloads/BeamDesk` by default, configurable in the setup page). |

---

## First-Time Tips & Troubleshooting FAQ

- **Mac says *"BeamDesk cannot be opened because it is from an unidentified developer"*:**  
  Right-click **BeamDesk** (or `Start BeamDesk.command`) → click **Open** → click **Open** again in the confirmation dialog.

- **My phone connects, or shows a black screen, or clicks don't move the mouse:**  
  Open the BeamDesk setup page (`http://127.0.0.1:8443/host`) on your computer and verify that **FFmpeg** is installed and both **Screen Recording** and **Accessibility** are enabled for **Terminal** (when using `BeamDesk.app` / `Start BeamDesk.command`) or BeamDesk. On macOS, **quit and reopen Terminal and BeamDesk** after enabling Screen Recording for the first time.

- **Windows SmartScreen or Firewall popup:**  
  If Windows SmartScreen appears, click **More info → Run anyway**. When Windows Firewall asks, allow BeamDesk on **Private networks** (your home Wi-Fi).

- **Phone says *"Couldn't reach your computer"*:**  
  Make sure both devices are on the **same Wi-Fi network** (not Guest Wi-Fi), turn off phone/PC VPNs, or switch the **Wi-Fi / Network Selector** dropdown in the BeamDesk dashboard and rescan the QR code.

- **Wrong PIN lockout:**  
  After 5 incorrect PIN attempts, pairing locks temporarily for security. Click **New PIN / Unlock** in the BeamDesk dashboard on your computer to generate a fresh PIN.

---

## Using BeamDesk Away From Home (Outside Your Wi-Fi)

- **Option A — Tailscale (Easiest, zero servers):**  
  Install [Tailscale](https://tailscale.com/) on both your computer and your phone. Once connected, pick your `100.x.x.x` Tailscale address in the BeamDesk dashboard's **Wi-Fi / Network Selector** and scan the updated QR code.

- **Option B — Self-Hosted Internet Relay (Advanced):**  
  Run `beamdesk-relay --web-dir ./web` (available in **Releases** with the bundled `./web` files, or built from `relay/` with `WEB_DIR=./web` pointing to `agent/cmd/beamdesk/webdist`) on a VPS or home server behind an HTTPS/WSS reverse proxy. Set `RELAY_SECRET` in your shell or service environment (see [.env.example](.env.example); variables are read from the process environment, not loaded automatically from a `.env` file), then enter your Relay URL (and optional STUN/TURN server) in the **Away from Home / Internet Relay (Advanced)** section of the BeamDesk dashboard.

---

## For Developers (Build from Source, Config & Architecture)

### Prerequisites
- **Go 1.24+**
- **Node.js 20+** (for building the `web/` interface)
- **FFmpeg** on `PATH`

### Build & Test Commands

```bash
# Run all tests (Go agent, relay, and TypeScript web client)
make test

# Build macOS (agent/bin/beamdesk) and Windows (agent/bin/beamdesk.exe)
make build

# Build the standalone internet signaling relay (relay/bin/beamdesk-relay)
make build-relay

# Build release zip archives for macOS and Windows
make package
```

### Configuration, CLI Flags & Environment Variables

BeamDesk saves settings automatically to `config.json` in your OS user configuration directory (for example, `~/Library/Application Support/BeamDesk/config.json` on macOS or `%AppData%\BeamDesk\config.json` on Windows).

You can override any setting via CLI flags:
- `--port` — Listening port (`1024–65535`, default `8443`)
- `--fps` — Capture frame rate (`1–120`, default `60`)
- `--tls` — Enable self-signed HTTPS
- `--share-dir` — Shared Files Folder path (default `~/Downloads/BeamDesk`)
- `--preferred-ip` — Preferred LAN/Tailscale IP address for QR pairing
- `--auto-open` — Automatically open the `/host` setup page on startup (default `true`; `--auto-open=false` disables it)
- `--no-open` — Do not open the `/host` setup page on startup *(CLI-only flag)*
- `--config` — Custom path to `config.json` *(CLI-only flag)*
- `--web-dir` — Serve custom static web assets from a local directory instead of the embedded UI *(CLI-only flag)*
- `--relay`, `--relay-secret` — Internet signaling relay URL and shared secret
- `--stun`, `--turn`, `--turn-user`, `--turn-pass` — STUN/TURN ICE server settings

Equivalent `BEAMDESK_*` environment variables are supported for all persisted settings (`BEAMDESK_PORT`, `BEAMDESK_FPS`, `BEAMDESK_TLS`, `BEAMDESK_SHARE_DIR`, `BEAMDESK_PREFERRED_IP`, `BEAMDESK_AUTO_OPEN`, `BEAMDESK_RELAY`, `BEAMDESK_RELAY_SECRET`, `BEAMDESK_STUN`, `BEAMDESK_TURN`, `BEAMDESK_TURN_USER`, `BEAMDESK_TURN_PASS`), plus `BEAMDESK_FFMPEG` to specify a custom `ffmpeg` executable path. (`--config`, `--no-open`, and `--web-dir` are CLI-only flags.) See [.env.example](.env.example) for the complete list of agent and relay variables.

### Documentation
- [Architecture Guide](docs/architecture.md)
- [Setup UX Audit](docs/ux-setup-audit.md)
