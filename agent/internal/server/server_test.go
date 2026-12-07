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
