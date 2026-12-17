# BeamDesk

Control your Mac or Windows PC from your phone. BeamDesk runs on your computer and shows its desktop in Safari on iPhone or Chrome on Android. You can move the mouse, type, and transfer files without installing a phone app or creating an account.

## Connect for the first time

Connect your computer and phone to the **same Wi-Fi network**. Avoid guest Wi-Fi, which can prevent devices from reaching each other.

### 1. Download and start BeamDesk on your computer

Open [BeamDesk releases](https://github.com/giruuu/beamdesk/releases), download the ZIP for your computer, and extract all the files.

| Computer | Download | Open |
| --- | --- | --- |
| Windows (64-bit Intel or AMD) | `BeamDesk-Windows-x64.zip` | `Start BeamDesk.bat` |
| Mac with Apple silicon | `BeamDesk-macOS-arm64.zip` | `BeamDesk.app` |
| Mac with an Intel processor | `BeamDesk-macOS-x64.zip` | `BeamDesk.app` |

Unsure which Mac you have? Open **Apple menu → About This Mac**. An Apple M-series chip means Apple silicon.

Leave the Terminal or command window open while sharing. On a Mac, you can also start BeamDesk with `Start BeamDesk.command`.

### 2. Check the setup page on your computer

BeamDesk opens a checklist in your browser. If it doesn't open, go to [BeamDesk Setup](http://127.0.0.1:8443/host) **on your computer**.

**Windows**

- If the checklist says FFmpeg is missing, run `Install-FFmpeg.bat` from the extracted folder, then restart BeamDesk. FFmpeg captures your screen.
- If Windows Firewall asks, allow BeamDesk on **Private networks** only.

**Mac**

- If FFmpeg is missing, run `brew install ffmpeg` in Terminal using [Homebrew](https://brew.sh).
- Open **System Settings → Privacy & Security**. Give **Terminal** permission to record the screen and control the mouse and keyboard. The settings are **Screen Recording** (or **Screen & System Audio Recording**) and **Accessibility**.
- Quit and reopen Terminal and BeamDesk after changing permissions. If you run the BeamDesk executable directly, grant those permissions to BeamDesk instead.

### 3. Connect from your phone

1. Use your phone's camera to scan the QR code on the computer's setup page.
2. Open the link in **Safari** on iPhone or **Chrome** on Android.
3. If the PIN field is empty, enter the PIN shown on your computer. Tap **Connect**.

You should now see your desktop on your phone. To **stop sharing**, press **Ctrl+C** in the BeamDesk window on your computer.

## Control your computer

BeamDesk starts in **Trackpad mode**. Your phone screen works like a laptop trackpad. To tap directly on an item instead, tap **TP** in the top bar to switch to **Touch**.

| What you want to do | On your phone |
| --- | --- |
| Move the pointer | Slide one finger in Trackpad mode. |
| Click | Tap once. In Touch mode, tap the item itself. |
| Right-click | Press and hold, or tap with two fingers. |
| Drag or select text | Tap once, then immediately touch again and slide. |
| Scroll | Slide up or down on the strip along the right edge. |
| Zoom and pan | Pinch with two fingers to zoom up to 4×. Slide two fingers to move around. Tap the zoom indicator to reset. |
| Type or use shortcuts | Tap the keyboard icon. The shortcut bar includes Esc, Tab, Ctrl, Cmd, Alt, and arrow keys. |
| Rotate the desktop | Open **⋯ → Rotate 90°**. This works even with rotation lock on. |

## Transfer files

Open **⋯ → Files** on your phone. By default, BeamDesk uses the **BeamDesk** folder inside **Downloads** on your computer. You can change the **Shared Files Folder** on the setup page.

- **Phone to computer** — Tap **Send to Desktop** and choose the files to send.
- **Computer to phone** — Put files in the shared folder on your computer. Tap **Refresh** on your phone, then choose a file to download.

## Troubleshooting

| Problem | What to try |
| --- | --- |
| My phone can't reach my computer. | Check that both devices are on the same Wi-Fi. If a VPN is active, check whether it allows local connections. On the setup page, choose your Wi-Fi address under **Wi-Fi / Network Selector** and scan the new QR code. |
| I see a black screen. | Check that FFmpeg is installed. On a Mac, check Screen Recording permission, then quit and reopen Terminal and BeamDesk. |
| I can see my Mac, but clicks or typing don't work. | Check **Accessibility** permission for Terminal or BeamDesk, depending on how you started it. |
| Pairing is locked after five incorrect PIN attempts. | Click **New PIN / Unlock** on the computer's setup page, then use the new PIN. |
| macOS blocks the first launch. | If you trust the download, right-click the app and choose **Open**. If needed, use **System Settings → Privacy & Security → Open Anyway**. |
| Windows SmartScreen blocks the first launch. | Only if you trust the download, choose **More info → Run anyway**. |

## Connect away from home

### Using Tailscale

1. Install [Tailscale](https://tailscale.com/) on your computer and phone and connect both to the same Tailscale network.
2. On the computer's setup page, select the Tailscale address (`100.x.x.x`) under **Wi-Fi / Network Selector**.
3. Scan the updated QR code with your phone and tap **Connect**.

### Hosting your own relay

If you manage a Linux server, you can run a relay to help your phone and computer establish a connection over the internet.

1. Download and extract the Linux relay archive from [BeamDesk releases](https://github.com/giruuu/beamdesk/releases).
2. Set `RELAY_SECRET` to a long, random value in the server's shell or service environment.
3. From the extracted folder, run `./beamdesk-relay --web-dir ./web`. Place the relay behind a reverse proxy that supports HTTPS and secure WebSockets (WSS).
4. On your computer, open **Away from Home / Internet Relay (Advanced)** in BeamDesk Setup. Enter the relay URL and the same secret. Add STUN or TURN server settings if needed.

## Build from source

You'll need Go 1.24+, Node.js 20+, npm, Make, and a Unix-compatible shell. Install FFmpeg on your `PATH` to run BeamDesk. Mac builds require macOS and Xcode Command Line Tools.

Run these commands from the repository root.

| Command | Result |
| --- | --- |
| `make test` | Runs the desktop, relay, and web client tests. |
| `make build-web` | Builds the web interface and copies it to `agent/cmd/beamdesk/webdist`. |
| `make build-windows` | Builds `agent/bin/beamdesk.exe` for 64-bit Windows. |
| `make build` | On a Mac, builds both `agent/bin/beamdesk` and `agent/bin/beamdesk.exe`. |
| `make build-relay` | Builds `relay/bin/beamdesk-relay`. Use `--web-dir agent/cmd/beamdesk/webdist` from the repository root after building the web interface. |
| `make package` | Creates Windows and Linux relay archives in `dist/`. On a Mac, also packages the native Mac build. |

## Configuration

For everyday use, change settings on the computer's setup page. BeamDesk saves them in the following locations.

- **macOS** — `~/Library/Application Support/BeamDesk/config.json`
- **Windows** — `%AppData%\BeamDesk\config.json`

| Command-line flag | Purpose |
| --- | --- |
| `--port` | Listening port from 1024 to 65535. Default is 8443. |
| `--fps` | Frames per second from 1 to 120. Default is 60. |
| `--tls` | Enable HTTPS with a self-signed certificate. |
| `--share-dir` | Set the shared folder. Default is `~/Downloads/BeamDesk`. |
| `--preferred-ip` | Choose the local or Tailscale address for the QR code. |
| `--auto-open=false` | Disable automatic opening of the setup page. |
| `--no-open` | Skip opening the setup page for this launch. |
| `--config` | Use a different configuration file. |
| `--web-dir` | Serve web files from a directory instead of the embedded interface. |
| `--relay`, `--relay-secret` | Set the relay URL and shared secret. |
| `--stun`, `--turn`, `--turn-user`, `--turn-pass` | Configure STUN and TURN servers for remote connections. |

See [.env.example](.env.example) for environment variables, including `BEAMDESK_FFMPEG` for a custom FFmpeg path. The `--config`, `--no-open`, and `--web-dir` flags are command-line only for the desktop app. Neither the desktop app nor the relay loads a `.env` file automatically. Set variables in your shell or service environment.

For more detail, see the [architecture guide](docs/architecture.md) and [setup UX audit](docs/ux-setup-audit.md).

## License

You can use, modify, and share BeamDesk for noncommercial purposes under the [BeamDesk Noncommercial License](LICENSE). Commercial use, including internal use by a for-profit business, requires prior written permission from the copyright holders.
