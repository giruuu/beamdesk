# BeamDesk MVP Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the BeamDesk cross-platform remote desktop MVP (Go `pion/webrtc` desktop agent for macOS & Windows + Mobile PWA for Android & iOS + optional signaling relay).

**Architecture:** The `agent/` Go binary serves an embedded HTTPS Mobile PWA, authenticates the phone via a 6-digit pairing PIN, streams H.264 Constrained Baseline video over `pion/webrtc`, and injects mouse/keyboard events received on a WebRTC DataChannel into macOS (`CGEvent`) or Windows (`SendInput`). An optional `relay/` Go WebSocket server enables over-the-internet signaling alongside STUN/TURN.

**Tech Stack:** Go 1.27 (`pion/webrtc/v4`, `gorilla/websocket`), TypeScript + Vite + Vitest, `ffmpeg` (initial `VideoSource` backend), `CGEvent` (macOS), `SendInput` (Windows).

**Spec:** [2026-12-08-beamdesk-design.md](../../specs/2026-12-08-beamdesk-design.md)

## Global Constraints

- Repository root: `/Users/giru/.gemini/antigravity/scratch/beamdesk` (GitHub: `giruuu/beamdesk`, private).
- H.264 profile must be Constrained Baseline (`profile-level-id=42e01f`) for iOS Safari and Android Chrome compatibility.
- Normalized coordinates `(x, y)` must be clamped to `[0.0, 1.0]` before scaling to screen pixels.
- PIN verification must be constant-time and lock out after 5 failed attempts.

---

### Task 1: Go Module & Pairing/Auth Service

**Files:**
- Create: `agent/go.mod`
- Create: `agent/internal/auth/auth.go`
- Test: `agent/internal/auth/auth_test.go`

**Interfaces:**
- Produces:
  - `type Service struct`
  - `func NewService() (*Service, error)`
  - `func (s *Service) PIN() string`
  - `func (s *Service) ExchangePIN(pin string) (token string, err error)`
  - `func (s *Service) ValidateToken(token string) bool`
  - `var ErrInvalidPIN = errors.New("invalid pin")`
  - `var ErrLockedOut = errors.New("too many failed attempts")`

- [ ] **Step 1: Initialize Go module and write failing auth tests**

Run `go mod init github.com/giruuu/beamdesk/agent` in `agent/`. Create `agent/internal/auth/auth_test.go`:

```go
package auth

import (
	"errors"
	"testing"
)

func TestExchangePINAndValidateToken(t *testing.T) {
	svc, err := NewService()
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	if len(svc.PIN()) != 6 {
		t.Fatalf("expected 6-digit PIN, got %q", svc.PIN())
	}

	tok, err := svc.ExchangePIN(svc.PIN())
	if err != nil {
		t.Fatalf("ExchangePIN(valid) error = %v", err)
	}
	if !svc.ValidateToken(tok) {
		t.Fatalf("ValidateToken(issued) = false, want true")
	}
	if svc.ValidateToken("bogus-token") {
		t.Fatalf("ValidateToken(bogus) = true, want false")
	}
}

func TestLockoutAfterFiveFailedAttempts(t *testing.T) {
	svc, err := NewService()
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	for i := 0; i < 5; i++ {
		_, err := svc.ExchangePIN("000000")
		if svc.PIN() == "000000" {
			t.Skip("generated PIN happened to be 000000")
		}
		if !errors.Is(err, ErrInvalidPIN) {
			t.Fatalf("attempt %d: got %v, want ErrInvalidPIN", i+1, err)
		}
	}
	_, err = svc.ExchangePIN(svc.PIN())
	if !errors.Is(err, ErrLockedOut) {
		t.Fatalf("after 5 failures: got %v, want ErrLockedOut", err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd agent && go test ./internal/auth -v`
Expected: FAIL with undefined `NewService` / `ErrInvalidPIN`.

- [ ] **Step 3: Implement `agent/internal/auth/auth.go`**

```go
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"sync"
)

const maxFailedAttempts = 5

var (
	ErrInvalidPIN = errors.New("invalid pin")
	ErrLockedOut  = errors.New("too many failed attempts")
)

type Service struct {
	mu       sync.Mutex
	pin      string
	failures int
	tokens   map[string]struct{}
}

func NewService() (*Service, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return nil, fmt.Errorf("generate pin: %w", err)
	}
	return &Service{
		pin:    fmt.Sprintf("%06d", n.Int64()),
		tokens: make(map[string]struct{}),
	}, nil
}

func (s *Service) PIN() string {
	return s.pin
}

func (s *Service) ExchangePIN(pin string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.failures >= maxFailedAttempts {
		return "", ErrLockedOut
	}
	if subtle.ConstantTimeCompare([]byte(pin), []byte(s.pin)) != 1 {
		s.failures++
		return "", ErrInvalidPIN
	}
	s.failures = 0
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	tok := hex.EncodeToString(buf)
	s.tokens[tok] = struct{}{}
	return tok, nil
}

func (s *Service) ValidateToken(token string) bool {
	if token == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.tokens[token]
	return ok
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd agent && go test ./internal/auth -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add agent/go.mod agent/internal/auth/
git commit -m "feat(agent): add PIN pairing and token auth service"
```

---

### Task 2: Self-Signed TLS & Embedded HTTPS Server

**Files:**
- Create: `agent/internal/server/tls.go`
- Create: `agent/internal/server/server.go`
- Test: `agent/internal/server/server_test.go`

**Interfaces:**
- Consumes: `auth.Service`
- Produces:
  - `func GenerateSelfSignedCert(ips []net.IP) (tls.Certificate, error)`
  - `func NewHandler(authSvc *auth.Service, wsHandler http.Handler, staticFS fs.FS) http.Handler`

- [ ] **Step 1: Write failing server tests**

Create `agent/internal/server/server_test.go`:

```go
package server

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/giruuu/beamdesk/agent/internal/auth"
)

func TestGenerateSelfSignedCert(t *testing.T) {
	cert, err := GenerateSelfSignedCert([]net.IP{net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("GenerateSelfSignedCert() error = %v", err)
	}
	if len(cert.Certificate) == 0 {
		t.Fatal("expected non-empty certificate chain")
	}
}

func TestPairEndpoint(t *testing.T) {
	authSvc, _ := auth.NewService()
	static := fstest.MapFS{"index.html": {Data: []byte("<h1>BeamDesk</h1>")}}
	h := NewHandler(authSvc, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), static)

	body, _ := json.Marshal(map[string]string{"pin": authSvc.PIN()})
	req := httptest.NewRequest(http.MethodPost, "/api/pair", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/pair status = %d, want 200", rec.Code)
	}
	var resp struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil || resp.Token == "" {
		t.Fatalf("expected non-empty token, got err=%v token=%q", err, resp.Token)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd agent && go test ./internal/server -v`
Expected: FAIL with undefined `GenerateSelfSignedCert` / `NewHandler`.

- [ ] **Step 3: Implement `tls.go` and `server.go`**

`agent/internal/server/tls.go`:
```go
package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"time"
)

func GenerateSelfSignedCert(ips []net.IP) (tls.Certificate, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "BeamDesk Local"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  ips,
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return tls.Certificate{}, err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return tls.Certificate{}, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return tls.X509KeyPair(certPEM, keyPEM)
}
```

`agent/internal/server/server.go`:
```go
package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"

	"github.com/giruuu/beamdesk/agent/internal/auth"
)

func NewHandler(authSvc *auth.Service, wsHandler http.Handler, staticFS fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("POST /api/pair", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PIN string `json:"pin"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		tok, err := authSvc.ExchangePIN(req.PIN)
		if errors.Is(err, auth.ErrLockedOut) {
			http.Error(w, "locked out", http.StatusTooManyRequests)
			return
		}
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"token": tok})
	})
	mux.Handle("/ws", wsHandler)
	mux.Handle("/", http.FileServerFS(staticFS))
	return mux
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd agent && go test ./internal/server -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add agent/internal/server/
git commit -m "feat(agent): add self-signed TLS and HTTPS pairing server"
```

---

### Task 3: Input Protocol & Coordinate Scaling

**Files:**
- Create: `agent/internal/input/event.go`
- Create: `agent/internal/input/injector.go`
- Create: `agent/internal/input/injector_darwin.go`
- Create: `agent/internal/input/injector_windows.go`
- Test: `agent/internal/input/event_test.go`

**Interfaces:**
- Produces:
  - `type Event struct { Type string; X, Y float64; Button string; DeltaY float64; Key string; Down bool }`
  - `func ParseEvent(raw []byte) (Event, error)`
  - `func ScaleCoords(x, y float64, width, height int) (int, int)`
  - `type Injector interface { Inject(ev Event) error }`
  - `func NewInjector() Injector`

- [ ] **Step 1: Write failing input parsing & scaling tests**

Create `agent/internal/input/event_test.go`:

```go
package input

import "testing"

func TestScaleCoordsClampsAndScales(t *testing.T) {
	x, y := ScaleCoords(0.5, 0.25, 1920, 1080)
	if x != 960 || y != 270 {
		t.Fatalf("got (%d, %d), want (960, 270)", x, y)
	}
	x, y = ScaleCoords(-0.5, 1.5, 1920, 1080)
	if x != 0 || y != 1079 {
		t.Fatalf("clamped got (%d, %d), want (0, 1079)", x, y)
	}
}

func TestParseEvent(t *testing.T) {
	ev, err := ParseEvent([]byte(`{"type":"click","x":0.5,"y":0.5,"button":"left"}`))
	if err != nil {
		t.Fatalf("ParseEvent() error = %v", err)
	}
	if ev.Type != "click" || ev.Button != "left" {
		t.Fatalf("unexpected event: %+v", ev)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd agent && go test ./internal/input -v`
Expected: FAIL with undefined `ScaleCoords` / `ParseEvent`.

- [ ] **Step 3: Implement `event.go`, `injector.go`, `injector_darwin.go`, `injector_windows.go`**

`agent/internal/input/event.go`:
```go
package input

import (
	"encoding/json"
	"errors"
)

type Event struct {
	Type   string  `json:"type"`
	X      float64 `json:"x,omitempty"`
	Y      float64 `json:"y,omitempty"`
	Button string  `json:"button,omitempty"`
	DeltaY float64 `json:"deltaY,omitempty"`
	Key    string  `json:"key,omitempty"`
	Down   bool    `json:"down,omitempty"`
}

func ParseEvent(raw []byte) (Event, error) {
	var ev Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		return Event{}, err
	}
	if ev.Type == "" {
		return Event{}, errors.New("missing event type")
	}
	return ev, nil
}

func ScaleCoords(x, y float64, width, height int) (int, int) {
	if width <= 0 || height <= 0 {
		return 0, 0
	}
	if x < 0 {
		x = 0
	} else if x > 1 {
		x = 1
	}
	if y < 0 {
		y = 0
	} else if y > 1 {
		y = 1
	}
	px := int(x * float64(width))
	py := int(y * float64(height))
	if px >= width {
		px = width - 1
	}
	if py >= height {
		py = height - 1
	}
	return px, py
}
```

`agent/internal/input/injector.go`:
```go
package input

type Injector interface {
	Inject(ev Event) error
}
```

`agent/internal/input/injector_darwin.go` uses CGo `CoreGraphics` (`CGMainDisplayID`, `CGDisplayPixelsWide`, `CGDisplayPixelsHigh`, `CGEventCreateMouseEvent`, `CGEventCreateScrollWheelEvent`, `CGEventPost`) for mouse move/click/scroll and `CGEventCreateKeyboardEvent` for key events.
`agent/internal/input/injector_windows.go` uses `golang.org/x/sys/windows` / `user32.dll` (`GetSystemMetrics`, `SendInput`) for mouse and keyboard injection.

- [ ] **Step 4: Run test and verify cross-platform compilation**

Run: `cd agent && go test ./internal/input -v && GOOS=windows GOARCH=amd64 go build ./internal/input`
Expected: PASS and Windows build succeeds.

- [ ] **Step 5: Commit**

```bash
git add agent/internal/input/
git commit -m "feat(agent): add input event parser and macOS/Windows injectors"
```

---

### Task 4: Video Capture Interface & H.264 Annex-B Streamer

**Files:**
- Create: `agent/internal/capture/source.go`
- Create: `agent/internal/capture/annexb.go`
- Create: `agent/internal/capture/ffmpeg.go`
- Test: `agent/internal/capture/annexb_test.go`

**Interfaces:**
- Produces:
  - `type VideoSource interface { Start(ctx context.Context) (<-chan []byte, error) }`
  - `func SplitNALUnits(data []byte) [][]byte`
  - `func NewFFmpegSource(fps int) *FFmpegSource`

- [ ] **Step 1: Write failing Annex-B NAL unit splitter test**

Create `agent/internal/capture/annexb_test.go`:

```go
package capture

import (
	"bytes"
	"testing"
)

func TestSplitNALUnits(t *testing.T) {
	stream := []byte{
		0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0xe0, 0x1f,
		0x00, 0x00, 0x01, 0x68, 0xce, 0x3c, 0x80,
	}
	nals := SplitNALUnits(stream)
	if len(nals) != 2 {
		t.Fatalf("got %d NALs, want 2", len(nals))
	}
	if !bytes.Equal(nals[0], []byte{0x67, 0x42, 0xe0, 0x1f}) {
		t.Fatalf("unexpected NAL[0]: %x", nals[0])
	}
	if !bytes.Equal(nals[1], []byte{0x68, 0xce, 0x3c, 0x80}) {
		t.Fatalf("unexpected NAL[1]: %x", nals[1])
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd agent && go test ./internal/capture -v`
Expected: FAIL with undefined `SplitNALUnits`.

- [ ] **Step 3: Implement `source.go`, `annexb.go`, and `ffmpeg.go`**

`annexb.go` implements `SplitNALUnits` scanning for `0x000001` and `0x00000001` start codes; `ffmpeg.go` launches `ffmpeg` with `-f avfoundation -i 1:none` on `runtime.GOOS == "darwin"` and `-f gdigrab -i desktop` on `runtime.GOOS == "windows"`, encoding H.264 Constrained Baseline (`-c:v libx264 -profile:v baseline -tune zerolatency -pix_fmt yuv420p -f h264 -`).

- [ ] **Step 4: Run test to verify it passes**

Run: `cd agent && go test ./internal/capture -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add agent/internal/capture/
git commit -m "feat(agent): add VideoSource interface, Annex-B parser, and ffmpeg capture"
```

---

### Task 5: WebRTC Engine, Signaling WebSocket & Agent CLI

**Files:**
- Create: `agent/internal/rtc/signaling.go`
- Create: `agent/internal/rtc/peer.go`
- Create: `agent/cmd/beamdesk/main.go`
- Create: `agent/cmd/beamdesk/web_embed.go`
- Test: `agent/internal/rtc/signaling_test.go`

**Interfaces:**
- Consumes: `auth.Service`, `input.Injector`, `capture.VideoSource`, `server.NewHandler`
- Produces: runnable `beamdesk` binary serving HTTPS + WebSocket signaling + WebRTC H.264 stream + DataChannel input.

- [ ] **Step 1: Write failing signaling auth test**

Create `agent/internal/rtc/signaling_test.go` verifying that `/ws` rejects missing/invalid bearer tokens with `401 Unauthorized`.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd agent && go test ./internal/rtc -v`
Expected: FAIL.

- [ ] **Step 3: Implement `signaling.go`, `peer.go`, `main.go`**

Add `github.com/pion/webrtc/v4`, `github.com/gorilla/websocket`, and `github.com/skip2/go-qrcode` to `agent/go.mod`. Wire WebSocket signaling, `pion/webrtc` H.264 `TrackLocalStaticSample`, `input` DataChannel → `input.Injector`, and QR code terminal output.

- [ ] **Step 4: Run all Go tests and build**

Run: `cd agent && go test ./... && go build ./cmd/beamdesk`
Expected: PASS and binary builds cleanly.

- [ ] **Step 5: Commit**

```bash
git add agent/
git commit -m "feat(agent): wire WebRTC streaming, signaling WebSocket, and CLI"
```

---

### Task 6: Mobile PWA Client (`web/`)

**Files:**
- Create: `web/package.json`
- Create: `web/tsconfig.json`
- Create: `web/index.html`
- Create: `web/public/manifest.json`
- Create: `web/src/gestures.ts`
- Create: `web/src/rtc.ts`
- Create: `web/src/main.ts`
- Test: `web/src/gestures.test.ts`

- [ ] **Step 1: Initialize `web/` with Vite + TypeScript + Vitest and write failing gesture tests**

Create `web/src/gestures.test.ts` testing `normalizeCoords(clientX, clientY, rect)` and touch-to-input mapping (single tap → `click`, two-finger tap → `rightClick`, two-finger drag → `scroll`).

- [ ] **Step 2: Run `npm test` to verify it fails**

Run: `cd web && npm test`
Expected: FAIL.

- [ ] **Step 3: Implement `gestures.ts`, `rtc.ts`, `main.ts`, `index.html`, and `manifest.json`**

Implement touch gesture recognition, PIN pairing form, `RTCPeerConnection` + `input` DataChannel, `<video playsinline autoplay muted>`, soft-keyboard input, and modifier bar (`Ctrl`, `Cmd`, `Alt`, `Esc`, `Tab`).

- [ ] **Step 4: Run tests and production build**

Run: `cd web && npm test && npm run build`
Expected: PASS and `web/dist/` builds cleanly.

- [ ] **Step 5: Commit**

```bash
git add web/
git commit -m "feat(web): add Mobile PWA client with touch gestures and WebRTC"
```

---

### Task 7: Optional Internet Signaling Relay (`relay/`)

**Files:**
- Create: `relay/go.mod`
- Create: `relay/main.go`
- Test: `relay/main_test.go`

- [ ] **Step 1: Write failing room-relay test**

Create `relay/main_test.go` verifying two WebSocket clients joining the same `?room=abc` forward messages to each other.

- [ ] **Step 2: Run test to verify it fails**

Run: `cd relay && go test ./... -v`
Expected: FAIL.

- [ ] **Step 3: Implement `relay/main.go`**

Simple room map forwarding SDP/ICE JSON frames between peers in the same room.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd relay && go test ./... -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add relay/
git commit -m "feat(relay): add optional WebSocket signaling relay for internet mode"
```
