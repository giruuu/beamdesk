package server

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/giruuu/beamdesk/agent/internal/auth"
	"github.com/giruuu/beamdesk/agent/internal/config"
	"github.com/giruuu/beamdesk/agent/internal/preflight"
)

func testHost(t *testing.T) (http.Handler, *Host, *auth.Service) {
	t.Helper()
	svc, err := auth.NewService()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.ShareDir = filepath.Join(dir, "share")
	cfg.RelayURL = "wss://relay.example"
	cfg.RelaySecret = "secret-relay"
	cfg.TURNPass = "secret-turn"
	h, err := NewHost(cfg, cfg, filepath.Join(dir, "settings", "config.json"), 8444, "room")
	if err != nil {
		t.Fatal(err)
	}
	h.discover = func() []preflight.Candidate {
		return []preflight.Candidate{
			{IP: "192.168.1.3", Iface: "en0", Preferred: true}, {IP: "100.64.1.4", Iface: "utun1"},
		}
	}
	assets := fstest.MapFS{"index.html": {Data: []byte("SPA")}}
	return NewHandlerWithHost(svc, nil, assets, h), h, svc
}

func request(handler http.Handler, path, body string) *httptest.ResponseRecorder {
	method := "GET"
	if body != "" {
		method = "POST"
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:9999"
	r.Host = "localhost:8444"
	r.Header.Set("Content-Type", "application/json; charset=utf-8")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func TestHostGuard(t *testing.T) {
	handler, _, _ := testHost(t)
	for _, path := range []string{"/host", "/host/", "/api/host/status", "/api/host/qr.png"} {
		for _, tc := range []struct {
			addr, host, origin string
			want               int
		}{
			{"192.168.1.2:1010", "localhost", "", 403},
			{"invalid", "localhost", "", 403},
			{"127.0.0.1", "example.org", "", 403},
			{"127.0.0.1", "localhost.example:8444", "", 403},
			{"127.0.0.1", "localhost", "https://example.org", 403},
			{"127.0.0.1", "localhost", "null", 403},
			{"127.0.0.1", "localhost", "https://localhost@other.example", 403},
			{"127.0.0.1:9000", "127.0.0.1:8444", "http://127.0.0.1:8444", 200},
			{"[::1]:1010", "[::1]:8444", "http://[::1]:8444", 200},
			{"::1", "localhost", "", 200},
			{"[::ffff:127.0.0.1]:9000", "[::ffff:127.0.0.1]:8444", "http://[::ffff:127.0.0.1]:8444", 200},
			{"[::ffff:192.168.1.2]:9000", "[::1]", "", 403},
			{"::1", "[::ffff:192.168.1.2]", "", 403},
			{"::1", "[::1]", "", 200},
			{"::1", "localhost:bad", "", 403},
			{"::1", "localhost:65536", "", 403},
			{"::1", "[localhost]", "", 403},
			{"::1", "localhost", "http://localhost/path", 403},
		} {
			r := httptest.NewRequest("GET", path, nil)
			r.RemoteAddr, r.Host = tc.addr, tc.host
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Errorf("%s %+v got %d", path, tc, w.Code)
			}
		}
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 200 || w.Body.String() != "SPA" {
		t.Fatal("mobile page unavailable")
	}
	for _, tc := range []struct {
		mime, site, origin string
		want               int
	}{
		{"text/plain", "", "", 415},
		{"application/jsonp", "", "", 415},
		{"application/json; broken", "", "", 415},
		{"application/json", "same-site", "http://localhost:8444", 403},
		{"application/json", "none", "http://localhost:8444", 403},
		{"application/json", "same-origin", "https://localhost:8444", 403},
		{"application/json", "same-origin", "http://localhost:8443", 403},
		{"application/json", "same-origin", "http://127.0.0.1:8444", 403},
		{"application/x-www-form-urlencoded", "", "", 415},
		{"application/json", "cross-site", "", 403},
		{"application/json", "same-origin", "http://elsewhere.test", 403},
		{"application/json", "same-origin", "http://localhost:8444", 200},
	} {
		r := httptest.NewRequest("POST", "/api/host/reset-pin", nil)
		r.RemoteAddr = "127.0.0.1"
		r.Host = "localhost:8444"
		r.Header.Set("Content-Type", tc.mime)
		if tc.site != "" {
			r.Header.Set("Sec-Fetch-Site", tc.site)
		}
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%+v got %d", tc, w.Code)
		}
	}
}

func TestStatusAndConfig(t *testing.T) {
	handler, h, svc := testHost(t)
	w := request(handler, "/api/host/status", "")
	var s HostStatus
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if !s.FirstRun || s.LockedOut || s.RemainingAttempts != 5 || s.Port != 8444 || s.RestartRequired ||
		s.PairURL != "http://192.168.1.3:8444/?pin="+svc.PIN() || s.RelayPairURL != "https://relay.example/?room=room&pin="+svc.PIN() ||
		!s.Config.RelaySecretSet || !s.Config.TURNPassSet || s.Preflight.OS != runtime.GOOS {
		t.Fatalf("%+v", s)
	}
	for _, key := range []string{`"relaySecret":`, `"turnPass":`, "secret-relay", "secret-turn"} {
		if strings.Contains(w.Body.String(), key) {
			t.Fatal("raw credentials in status")
		}
	}
	if runtime.GOOS != "darwin" && (s.Preflight.Accessibility != "not_applicable" || s.Preflight.ScreenRecording != "not_applicable") {
		t.Fatal(s.Preflight)
	}

	update := func(body string) HostStatus {
		t.Helper()
		w := request(handler, "/api/host/config", body)
		var result struct {
			OK, RestartRequired bool
			Status              HostStatus
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.OK || result.RestartRequired != result.Status.RestartRequired {
			t.Fatal(w.Code, w.Body.String())
		}
		return result.Status
	}
	dir := filepath.Join(t.TempDir(), "new-share")
	patch, _ := json.Marshal(map[string]any{"shareDir": dir, "fps": 30, "preferredIP": "100.64.1.4", "relaySecret": "", "firstRunCompleted": true, "autoOpenBrowser": false})
	s = update(string(patch))
	cfg, store := h.Current()
	saved, err := config.Read(h.path)
	if err != nil || cfg != saved || store.BaseDir() != dir || s.FirstRun || s.RestartRequired || s.SelectedIP != "100.64.1.4" || cfg.FPS != 30 || cfg.AutoOpenBrowser || cfg.RelaySecret != "secret-relay" || cfg.TURNPass != "secret-turn" {
		t.Fatal("incorrect partial save", s, err)
	}
	for _, change := range []string{`{"port":9000}`, `{"tls":true}`, `{"relayURL":""}`} {
		s = update(change)
		if !s.RestartRequired || s.Port != 8444 || s.Scheme != "http" || s.RelayPairURL == "" {
			t.Fatal("incorrect running settings", s)
		}
		if update(`{"port":8443,"tls":false,"relayURL":"wss://relay.example"}`).RestartRequired {
			t.Fatal("restart still required after reverting settings")
		}
	}
	s = update(`{"clearRelaySecret":true,"clearTurnPass":true}`)
	saved, err = config.Read(h.path)
	if err != nil || saved.RelaySecret != "" || saved.TURNPass != "" || s.Config.RelaySecretSet || s.Config.TURNPassSet {
		t.Fatal("credentials not cleared")
	}
	for _, body := range []string{`{"port":1023}`, `{"port":65536}`, `{"fps":0}`, `{"fps":121}`, `{"shareDir":""}`, `{"shareDir":"/"}`, `{"shareDir":"/etc"}`, `{"fps":45}{}`, "null"} {
		if w := request(handler, "/api/host/config", body); w.Code != 400 {
			t.Errorf("accepted %s", body)
		}
	}
	if current, _ := h.Current(); current != saved {
		t.Fatal("invalid settings changed state")
	}
}

func TestResetAndQR(t *testing.T) {
	handler, _, svc := testHost(t)
	pin := svc.PIN()
	for i := 0; i < 5; i++ {
		svc.ExchangePIN("wrong")
	}
	w := request(handler, "/api/host/reset-pin", "{}")
	var result struct {
		OK                         bool
		PIN, PairURL, RelayPairURL string
		Status                     HostStatus
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.OK || result.PIN == pin || result.PIN != svc.PIN() || result.Status.LockedOut || result.Status.RemainingAttempts != 5 ||
		!strings.HasSuffix(result.PairURL, result.PIN) || !strings.HasSuffix(result.RelayPairURL, result.PIN) {
		t.Fatal(w.Body.String())
	}
	for _, query := range []string{"", "?ip=100.64.1.4"} {
		w = request(handler, "/api/host/qr.png"+query, "")
		img, err := png.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("Cache-Control") != "no-store" || err != nil || img.Width != 320 || img.Height != 320 {
			t.Fatal("invalid QR", err)
		}
	}
	for _, query := range []string{"?ip=", "?ip=%zz", "?ip=127.0.0.1", "?ip=192.168.1.3&ip=invalid"} {
		if w = request(handler, "/api/host/qr.png"+query, ""); w.Code != 400 {
			t.Fatal("invalid QR address accepted")
		}
	}
	if w = request(handler, "/api/host/permissions", `{"target":"bad"}`); w.Code != 400 {
		t.Fatal("invalid permission accepted")
	}
	if runtime.GOOS != "darwin" {
		if w = request(handler, "/api/host/permissions", `{"target":"accessibility"}`); w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
}

func TestPartialSaveKeepsRuntimeOverridesOffDisk(t *testing.T) {
	saved := config.Defaults()
	saved.ShareDir = t.TempDir()
	saved.RelaySecret = "saved"
	live := saved
	live.RelaySecret = "override"
	live.TURNPass = "transient"
	live.Port = 9000
	h, err := NewHost(saved, live, filepath.Join(t.TempDir(), "config.json"), 9000, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.update([]byte(`{"firstRunCompleted":true,"relaySecret":"","turnPass":""}`)); err != nil {
		t.Fatal(err)
	}
	saved.FirstRunCompleted = true
	live.FirstRunCompleted = true
	if got, err := config.Read(h.path); err != nil || got != saved {
		t.Fatal("overrides persisted", err)
	}
	if got, _ := h.Current(); got != live {
		t.Fatal("lost live overrides")
	}
}

func TestHostHeaderMultiplicityAndTLS(t *testing.T) {
	handler, _, _ := testHost(t)
	for _, duplicate := range []string{"", "Origin", "Content-Type", "Sec-Fetch-Site"} {
		r := httptest.NewRequest("POST", "https://localhost:8444/api/host/reset-pin", strings.NewReader("{}"))
		r.RemoteAddr = "[::1]:1234"
		r.Header.Set("Origin", "https://localhost:8444")
		r.Header.Set("Content-Type", "Application/JSON; charset=utf-8")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		want := 200
		if duplicate != "" {
			r.Header.Add(duplicate, r.Header.Get(duplicate))
			want = 403
			if duplicate == "Content-Type" {
				want = 415
			}
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("duplicate %q: got %d, want %d", duplicate, w.Code, want)
		}
	}
}

func TestHostConfigNeverEchoesSecrets(t *testing.T) {
	handler, _, _ := testHost(t)
	for body, want := range map[string]int{
		`{"relaySecret":"new-relay","turnPass":"new-turn"}`:              200,
		`{"relaySecret":"new-relay","turnPass":"new-turn","fps":0}`:      400,
		`{"relaySecret":"new-relay","turnPass":"new-turn","port":"bad"}`: 400,
	} {
		w := request(handler, "/api/host/config", body)
		if w.Code != want {
			t.Errorf("got status %d, want %d", w.Code, want)
		}
		for _, secret := range []string{"new-relay", "new-turn", "secret-relay", "secret-turn"} {
			if strings.Contains(w.Body.String(), secret) {
				t.Fatal("config response exposed a credential")
			}
		}
	}
}
