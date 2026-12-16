package main

import (
	"flag"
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

func TestFlags(t *testing.T) {
	for key, val := range map[string]string{"PORT": ":8090", "WEB_DIR": "www", "RELAY_SECRET": "secret-env", "STUN_URL": "stun:test", "TURN_URL": "turn:test", "TURN_USER": "Alice", "TURN_PASS": "password-env"} {
		t.Setenv(key, val)
	}
	f := flag.NewFlagSet("relay", flag.ContinueOnError)
	addr, opts, err := parseFlags(f, nil)
	if err != nil || addr != ":8090" || opts != (relayOptions{"secret-env", "www", "stun:test", "turn:test", "Alice", "password-env"}) {
		t.Fatal(addr, opts, err)
	}
	var help strings.Builder
	f.SetOutput(&help)
	f.PrintDefaults()
	if strings.Contains(help.String(), "-env") {
		t.Fatal("credentials in help")
	}
	addr, opts, err = parseFlags(flag.NewFlagSet("relay", flag.ContinueOnError), []string{"--port", "8123", "--web-dir", "newdir", "--stun", "s", "--turn", "t", "--turn-user", "Bob", "--turn-pass", "pass", "--secret", "key"})
	if err != nil || addr != ":8123" || opts != (relayOptions{"key", "newdir", "s", "t", "Bob", "pass"}) {
		t.Fatal(addr, opts, err)
	}
}

func TestRelaySecretAndOrigin(t *testing.T) {
	srv := httptest.NewServer(newRelayHandlerWithOptions(relayOptions{Secret: "key"}))
	defer srv.Close()
	for _, tc := range []struct {
		room, secret, origin string
		want                 int
	}{
		{"noauth", "", "", 401},
		{"header", "key", "", 101},
		{"legacy&secret=key", "", srv.URL, 101},
		{"different", "key", "https://other.example", 403},
		{"same", "key", srv.URL, 101},
		{"path", "key", srv.URL + "/path", 403},
		{"null", "key", "null", 403},
		{"wrong-scheme", "key", "ws" + strings.TrimPrefix(srv.URL, "http"), 403},
		{"wrong-header&secret=key", "wrong", "", 401},
		{"duplicate&secret=key&secret=key", "", "", 401},
	} {
		headers := http.Header{}
		if tc.secret != "" {
			headers.Set("X-Relay-Secret", tc.secret)
		}
		if tc.origin != "" {
			headers.Set("Origin", tc.origin)
		}
		conn, resp, err := websocket.DefaultDialer.Dial(wsURL(srv.URL, "/ws?room="+tc.room), headers)
		if conn != nil {
			conn.Close()
		}
		if resp == nil || resp.StatusCode != tc.want {
			t.Errorf("%s: got %v %v", tc.room, resp, err)
		}
	}
}

func TestRelayOriginAndSecretMultiplicity(t *testing.T) {
	r := httptest.NewRequest("GET", "https://relay.example/ws", nil)
	r.Header.Set("Origin", "http://relay.example")
	if relayOrigin(r) {
		t.Fatal("accepted HTTP origin over TLS")
	}
	r.Header.Set("Origin", "https://relay.example")
	if !relayOrigin(r) {
		t.Fatal("rejected matching HTTPS origin")
	}
	r.Header.Add("Origin", "https://relay.example")
	if relayOrigin(r) || validSecret([]string{"key", "key"}, "key") {
		t.Fatal("accepted duplicate headers")
	}
}

func TestRelayICENoStore(t *testing.T) {
	rec := httptest.NewRecorder()
	newRelayHandlerWithOptions(relayOptions{TURNURL: "turn:test", TURNPwd: "test"}).ServeHTTP(rec, httptest.NewRequest("GET", "/api/ice", nil))
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("ICE response must not be cached")
	}
}
