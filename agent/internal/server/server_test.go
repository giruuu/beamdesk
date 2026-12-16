package server

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"github.com/giruuu/beamdesk/agent/internal/auth"
)

func TestGenerateSelfSignedCert(t *testing.T) {
	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("192.168.1.42")}
	cert, err := GenerateSelfSignedCert(ips)
	if err != nil {
		t.Fatalf("GenerateSelfSignedCert failed: %v", err)
	}

	if len(cert.Certificate) == 0 {
		t.Fatal("expected non-empty certificate chain")
	}

	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}

	pub, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok {
		t.Fatalf("expected ECDSA public key, got %T", leaf.PublicKey)
	}
	if pub.Curve != elliptic.P256() {
		t.Fatalf("expected P-256 curve, got %v", pub.Curve)
	}

	if !slices.Contains(leaf.DNSNames, "localhost") {
		t.Fatalf("expected SAN DNSNames to contain localhost, got %v", leaf.DNSNames)
	}

	for _, wantIP := range ips {
		found := false
		for _, gotIP := range leaf.IPAddresses {
			if gotIP.Equal(wantIP) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected SAN IPAddresses to contain %s, got %v", wantIP, leaf.IPAddresses)
		}
	}

	validity := leaf.NotAfter.Sub(leaf.NotBefore)
	if validity < 364*24*time.Hour || validity > 366*24*time.Hour {
		t.Fatalf("expected ~1 year validity, got %v", validity)
	}
}

func TestPairEndpoint(t *testing.T) {
	authSvc, err := auth.NewService()
	if err != nil {
		t.Fatalf("auth.NewService: %v", err)
	}

	staticFS := fstest.MapFS{
		"index.html": {Data: []byte("<html>ok</html>")},
	}
	handler := NewHandler(authSvc, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusSwitchingProtocols)
	}), staticFS)

	t.Run("valid PIN returns 200 and token", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{"pin": authSvc.PIN()})
		req := httptest.NewRequest(http.MethodPost, "/api/pair", bytes.NewReader(body))
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
		}

		var resp pairResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if resp.Token == "" {
			t.Fatal("expected non-empty token")
		}
		if !authSvc.ValidateToken(resp.Token) {
			t.Fatal("expected returned token to validate against auth service")
		}
	})

	t.Run("invalid PIN returns 401", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{"pin": "wrong0"})
		req := httptest.NewRequest(http.MethodPost, "/api/pair", bytes.NewReader(body))
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected status 401, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("health endpoint returns ok", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}
		var resp healthResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode health: %v", err)
		}
		if !resp.OK {
			t.Fatal("expected ok=true")
		}
	})
}

func TestPairErrorContract(t *testing.T) {
	svc, err := auth.NewService()
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(svc, nil, nil)
	for i := 1; i <= 6; i++ {
		w := request(handler, "/api/pair", `{"pin":"bad"}`)
		var result struct {
			Code, Error       string
			RemainingAttempts int
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if i < 5 {
			if w.Code != 401 || result.Code != "invalid_pin" || result.RemainingAttempts != 5-i || result.Error != "That PIN didn't match. Check the 6-digit code shown on your computer." {
				t.Fatal(w.Code, result)
			}
		} else if w.Code != 429 || result.Code != "locked_out" || result.RemainingAttempts != 0 || result.Error != "Too many wrong PIN attempts. Click 'New PIN / Unlock' in BeamDesk on your computer (or restart BeamDesk) to try again." {
			t.Fatal(w.Code, result)
		}
	}
}

func TestBoundedRequestBodies(t *testing.T) {
	handler, host, svc := testHost(t)
	before, _ := host.Current()
	pin, attempts := svc.PIN(), svc.RemainingAttempts()
	for _, path := range []string{"/api/pair", "/api/host/config", "/api/host/permissions", "/api/host/reset-pin"} {
		for body, want := range map[string]int{
			"{}{}": 400,
			"{}" + string(bytes.Repeat([]byte(" "), 64<<10)): 413,
		} {
			if w := request(handler, path, body); w.Code != want {
				t.Errorf("%s (%d bytes): got %d, want %d", path, len(body), w.Code, want)
			}
		}
	}
	if after, _ := host.Current(); before != after || svc.PIN() != pin || svc.RemainingAttempts() != attempts {
		t.Fatal("rejected request changed state")
	}
}
