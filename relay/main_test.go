package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func wsURL(serverURL, path string) string {
	return "ws" + strings.TrimPrefix(serverURL, "http") + path
}

func TestHealthEndpoint(t *testing.T) {
	srv := httptest.NewServer(newRelayHandler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/health")
	if err != nil {
		t.Fatalf("GET /health failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body failed: %v", err)
	}
	if string(body) != `{"ok":true}` {
		t.Fatalf("expected {\"ok\":true}, got %q", string(body))
	}
}

func TestRelayRoomIsolationAndExchange(t *testing.T) {
	srv := httptest.NewServer(newRelayHandler())
	defer srv.Close()

	c1, _, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "/ws?room=test1"), nil)
	if err != nil {
		t.Fatalf("dial c1 failed: %v", err)
	}
	defer c1.Close()

	c2, _, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "/ws?room=test1"), nil)
	if err != nil {
		t.Fatalf("dial c2 failed: %v", err)
	}
	defer c2.Close()

	other, _, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "/ws?room=other"), nil)
	if err != nil {
		t.Fatalf("dial other failed: %v", err)
	}
	defer other.Close()

	// c1 -> c2 text message
	wantText := `{"type":"offer","sdp":"v=0"}`
	if err := c1.WriteMessage(websocket.TextMessage, []byte(wantText)); err != nil {
		t.Fatalf("c1 write failed: %v", err)
	}

	_ = c2.SetReadDeadline(time.Now().Add(2 * time.Second))
	msgType, got, err := c2.ReadMessage()
	if err != nil {
		t.Fatalf("c2 read failed: %v", err)
	}
	if msgType != websocket.TextMessage || string(got) != wantText {
		t.Fatalf("c2 got (%d, %q), want (%d, %q)", msgType, string(got), websocket.TextMessage, wantText)
	}

	// c2 -> c1 binary message
	wantBin := []byte{0x01, 0x02, 0x03}
	if err := c2.WriteMessage(websocket.BinaryMessage, wantBin); err != nil {
		t.Fatalf("c2 write failed: %v", err)
	}

	_ = c1.SetReadDeadline(time.Now().Add(2 * time.Second))
	msgType, got, err = c1.ReadMessage()
	if err != nil {
		t.Fatalf("c1 read failed: %v", err)
	}
	if msgType != websocket.BinaryMessage || string(got) != string(wantBin) {
		t.Fatalf("c1 got (%d, %v), want (%d, %v)", msgType, got, websocket.BinaryMessage, wantBin)
	}

	// other room client must not receive anything
	_ = other.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	if mt, data, err := other.ReadMessage(); err == nil {
		t.Fatalf("other room client unexpectedly received message (%d, %q)", mt, string(data))
	}
}

func TestRelayRoomValidationAndCapacity(t *testing.T) {
	srv := httptest.NewServer(newRelayHandler())
	defer srv.Close()

	_, resp, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "/ws"), nil)
	if err == nil {
		t.Fatal("expected error when room query param is missing")
	}
	if resp == nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request, got %v", resp)
	}

	c1, _, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "/ws?room=cap"), nil)
	if err != nil {
		t.Fatalf("dial c1 failed: %v", err)
	}
	defer c1.Close()

	c2, _, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "/ws?room=cap"), nil)
	if err != nil {
		t.Fatalf("dial c2 failed: %v", err)
	}

	_, resp, err = websocket.DefaultDialer.Dial(wsURL(srv.URL, "/ws?room=cap"), nil)
	if err == nil {
		t.Fatal("expected error when room is full")
	}
	if resp == nil || resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict, got %v", resp)
	}

	// Close c2 and verify room slot is freed.
	_ = c2.Close()
	var c3 *websocket.Conn
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c3, _, err = websocket.DefaultDialer.Dial(wsURL(srv.URL, "/ws?room=cap"), nil)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("expected new client to join after disconnect, got: %v", err)
	}
	_ = c3.Close()
}
