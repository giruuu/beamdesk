package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"

	"github.com/giruuu/beamdesk/agent/internal/auth"
)

type pairRequest struct {
	PIN string `json:"pin"`
}

type pairResponse struct {
	Token string `json:"token"`
}

type healthResponse struct {
	OK bool `json:"ok"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// NewHandler constructs the HTTP handler for health checks, pairing,
// WebSocket upgrades, and embedded static frontend assets.
func NewHandler(authSvc *auth.Service, wsHandler http.Handler, staticFS fs.FS) http.Handler {
	return NewHandlerWithHost(authSvc, wsHandler, staticFS, nil)
}

func NewHandlerWithHost(authSvc *auth.Service, wsHandler http.Handler, staticFS fs.FS, host *Host) http.Handler {
	mux := http.NewServeMux()
	registerHost(mux, host, authSvc, staticFS)

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, healthResponse{OK: true})
	})

	mux.HandleFunc("POST /api/pair", func(w http.ResponseWriter, r *http.Request) {
		var req pairRequest
		if !readObject(w, r, &req) {
			return
		}

		tok, err := authSvc.ExchangePIN(req.PIN)
		if err != nil {
			status, code, message := http.StatusUnauthorized, "invalid_pin", "That PIN didn't match. Check the 6-digit code shown on your computer."
			remaining := authSvc.RemainingAttempts()
			if errors.Is(err, auth.ErrLockedOut) || remaining == 0 {
				status, code, message = http.StatusTooManyRequests, "locked_out", "Too many wrong PIN attempts. Click 'New PIN / Unlock' in BeamDesk on your computer (or restart BeamDesk) to try again."
				remaining = 0
			}
			writeJSON(w, status, map[string]any{"error": message, "code": code, "remainingAttempts": remaining})
			return
		}

		writeJSON(w, http.StatusOK, pairResponse{Token: tok})
	})

	if wsHandler != nil {
		mux.Handle("/ws", wsHandler)
	}

	if staticFS != nil {
		mux.Handle("/", http.FileServerFS(staticFS))
	}

	return mux
}

func readObject(w http.ResponseWriter, r *http.Request, dest any) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeJSON(w, http.StatusRequestEntityTooLarge, errorResponse{"request body too large"})
		return false
	}
	data = bytes.TrimSpace(data)
	if err != nil || len(data) == 0 || data[0] != '{' || json.Unmarshal(data, dest) != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{"invalid request body"})
		return false
	}
	return true
}
