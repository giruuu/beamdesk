package rtc

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/giruuu/beamdesk/agent/internal/auth"
	"github.com/giruuu/beamdesk/agent/internal/server"
	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v4"
)

func TestSignalingUnauthorized(t *testing.T) {
	authSvc, err := auth.NewService()
	if err != nil {
		t.Fatalf("NewService() error: %v", err)
	}

	h := server.NewHandler(authSvc, NewSignalingHandler(authSvc, nil, nil, 30), nil)
	ts := httptest.NewServer(h)
	defer ts.Close()

	tests := []struct {
		name string
		path string
	}{
		{name: "missing token", path: "/ws"},
		{name: "invalid token", path: "/ws?token=not-a-valid-token"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := http.Get(ts.URL + tc.path)
			if err != nil {
				t.Fatalf("GET %s error: %v", tc.path, err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("expected 401 Unauthorized, got %d", resp.StatusCode)
			}
		})
	}
}

func TestSignalingOfferAnswer(t *testing.T) {
	authSvc, err := auth.NewService()
	if err != nil {
		t.Fatalf("NewService() error: %v", err)
	}
	tok, err := authSvc.ExchangePIN(authSvc.PIN())
	if err != nil {
		t.Fatalf("ExchangePIN() error: %v", err)
	}

	h := server.NewHandler(authSvc, NewSignalingHandler(authSvc, nil, nil, 30), nil)
	ts := httptest.NewServer(h)
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws?token=" + tok
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("WebSocket dial error: %v (resp=%v)", err, resp)
	}
	defer conn.Close()

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("NewPeerConnection error: %v", err)
	}
	defer pc.Close()

	if _, err := pc.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{
		Direction: webrtc.RTPTransceiverDirectionRecvonly,
	}); err != nil {
		t.Fatalf("AddTransceiverFromKind error: %v", err)
	}
	if _, err := pc.CreateDataChannel("input", nil); err != nil {
		t.Fatalf("CreateDataChannel error: %v", err)
	}

	offer, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatalf("CreateOffer error: %v", err)
	}
	if err := pc.SetLocalDescription(offer); err != nil {
		t.Fatalf("SetLocalDescription error: %v", err)
	}

	if err := conn.WriteJSON(signalMessage{
		Type: "offer",
		SDP:  offer.SDP,
	}); err != nil {
		t.Fatalf("WriteJSON offer error: %v", err)
	}

	for {
		var msg signalMessage
		if err := conn.ReadJSON(&msg); err != nil {
			t.Fatalf("ReadJSON error: %v", err)
		}
		if msg.Type == "error" {
			t.Fatalf("unexpected signaling error: %s", msg.Error)
		}
		if msg.Type == "answer" {
			if msg.SDP == "" {
				t.Fatal("expected non-empty answer SDP")
			}
			return
		}
	}
}

func TestSignalingOrigin(t *testing.T) {
	svc, err := auth.NewService()
	if err != nil {
		t.Fatal(err)
	}
	token, err := svc.ExchangePIN(svc.PIN())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewSignalingHandler(svc, nil, nil, 30))
	defer srv.Close()
	for origin, want := range map[string]int{srv.URL: 101, "https://other.example": 403} {
		conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/?token="+token, http.Header{"Origin": {origin}})
		if conn != nil {
			conn.Close()
		}
		if resp == nil || resp.StatusCode != want {
			t.Errorf("origin %s got %v %v", origin, resp, err)
		}
	}
}

func TestRelaySecretHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Relay-Secret") != "private" || r.URL.RawQuery != "room=test" || r.URL.Path != "/ws" {
			t.Error("incorrect relay handshake")
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	endpoint, err := BuildRelayWSURL(srv.URL+"?secret=old", "test", "private")
	if err != nil || strings.Contains(endpoint, "private") || strings.Contains(endpoint, "secret") {
		t.Fatal("unexpected relay URL", err)
	}
	if err := runSingleRelayConn(context.Background(), endpoint, RelayConfig{RelaySecret: "private"}); !errors.Is(err, websocket.ErrBadHandshake) {
		t.Fatal("expected handshake refusal", err)
	}
}

type failingCapture struct{ immediateExit bool }

func (s failingCapture) Start(context.Context) (<-chan []byte, error) {
	if s.immediateExit {
		ch := make(chan []byte)
		close(ch)
		return ch, nil
	}
	return nil, errors.New("no FFmpeg")
}

func TestCaptureFailure(t *testing.T) {
	for _, exit := range []bool{true, false} {
		var messages []signalMessage
		onError := signalError(func(msg signalMessage) error { messages = append(messages, msg); return nil })
		streamVideo(context.Background(), failingCapture{exit}, nil, 0, onError)
		if len(messages) != 1 || messages[0].Type != "error" || messages[0].Code != "capture_failed" || messages[0].Error != "Connected, but your computer couldn't start screen sharing yet. Check the BeamDesk setup page on your computer (FFmpeg / Screen Recording permission)." {
			t.Fatal(messages)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		streamVideo(ctx, failingCapture{exit}, nil, 0, onError)
		if len(messages) != 1 {
			t.Fatal("cancellation reported as failure")
		}
	}
}

func TestRelayAuthStructuredErrors(t *testing.T) {
	svc, err := auth.NewService()
	if err != nil {
		t.Fatal(err)
	}
	wrong := "000000"
	if svc.PIN() == wrong {
		wrong = "111111"
	}

	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := wsUpgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Fatalf("upgrade: %v", err)
		}
		defer conn.Close()

		for attempt := 1; attempt <= 5; attempt++ {
			if err := conn.WriteJSON(signalMessage{Type: "auth", PIN: wrong}); err != nil {
				t.Fatalf("write auth: %v", err)
			}
			var resp signalMessage
			if err := conn.ReadJSON(&resp); err != nil {
				t.Fatalf("read error: %v", err)
			}
			wantCode := "invalid_pin"
			if attempt == 5 {
				wantCode = "locked_out"
			}
			if resp.Type != "error" || resp.Code != wantCode {
				t.Fatalf("attempt %d: got (%q, %q), want (error, %q)", attempt, resp.Type, resp.Code, wantCode)
			}
		}
	}))
	defer wsSrv.Close()

	wsURL := "ws" + strings.TrimPrefix(wsSrv.URL, "http")
	_ = runSingleRelayConn(context.Background(), wsURL, RelayConfig{Auth: svc, RoomID: "room"})
}
