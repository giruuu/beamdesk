# BeamDesk

![Go](https://img.shields.io/badge/Go-1.24+-00ADD8?style=flat-square&logo=go&logoColor=white)
![TypeScript](https://img.shields.io/badge/TypeScript-5.x-3178C6?style=flat-square&logo=typescript&logoColor=white)
![WebRTC](https://img.shields.io/badge/WebRTC-pion%2Fv4-333333?style=flat-square&logo=webrtc&logoColor=white)
![Platforms](https://img.shields.io/badge/Host-macOS%20%7C%20Windows-111827?style=flat-square)
![Client](https://img.shields.io/badge/Client-Android%20%7C%20iOS%20PWA-16a34a?style=flat-square)

**BeamDesk** is a low-latency, cross-platform remote desktop built in **Go (`pion/webrtc/v4`)** and **TypeScript**. Control your **macOS** or **Windows** computer directly from **Android** or **iPhone** in any mobile browser—no app store install required.

---

## Features

- **60 fps Hardware-Accelerated Streaming:** Uses WebRTC H.264 (`h264_videotoolbox` on macOS, `libx264` on Windows) with NACK/PLI packet recovery and strict constant frame rate (`-fps_mode cfr`).
- **Mobile-First Trackpad & Touch Controls:**
  - **Trackpad Mode (`TP`):** 1-finger slide with pointer acceleration, tap to left-click, long-press or 2-finger tap to right-click, tap-then-drag for window/text selection, and a 1-handed right-edge scroll strip.
  - **Touch Mode (`Touch`):** Direct tap-where-you-touch cursor positioning.
  - **Pinch-to-Zoom (`1x`–`4x`) & Rotate 90°:** Full landscape support even with phone rotation lock enabled.
- **Instant QR Pairing:** Single binary embeds the compiled PWA (`embed.FS`), generates a 6-digit PIN (rate-limited after 5 failed attempts), and prints a terminal QR code.
- **Cross-Platform Input Injection:** Native `CoreGraphics` (`CGEvent`) on macOS and `user32.dll` (`SendInput`) on Windows.
- **Optional Internet Signaling Relay:** Includes a standalone `relay/` WebSocket room server for WAN/internet signaling alongside STUN/TURN.

---

## Architecture

```
Phone (Android Chrome / iOS Safari PWA)
  ├── WebRTC Video (<video>, H.264 Constrained Baseline)
  ├── WebRTC DataChannel ("input": rmove, click, scroll, key)
  └── WebSocket Signaling (/ws?token=...)
          │
          ▼
Desktop Agent (Go binary — macOS / Windows)
  ├── auth/     6-digit PIN pairing + constant-time token auth
  ├── server/   Embedded PWA + REST/WS server (HTTP or --tls)
  ├── capture/  VideoSource -> H.264 Annex-B NAL streamer
  ├── input/    CGEvent (macOS) & SendInput (Windows) injectors
  └── rtc/      pion/webrtc/v4 PeerConnection + NACK/PLI recovery
```

---

## Quick Start

### Prerequisites
- **Go 1.24+**
- **Node.js 20+** (for building the `web/` PWA)
- **FFmpeg** on `PATH` (`brew install ffmpeg` on macOS)

### Build & Run

```bash
# Run all tests (Go agent, relay, and TypeScript PWA)
make test

# Build macOS (agent/bin/beamdesk) and Windows (agent/bin/beamdesk.exe)
make build

# Start BeamDesk on macOS (grant Screen Recording & Accessibility when prompted)
./agent/bin/beamdesk
```

Scan the printed QR code on your Android phone (Chrome) or iPhone (Safari) and tap **Connect**.

### Docs
- [Design Spec](docs/superpowers/specs/2026-12-08-beamdesk-design.md)
- [Implementation Plan](docs/superpowers/plans/2026-12-08-beamdesk-mvp.md)
