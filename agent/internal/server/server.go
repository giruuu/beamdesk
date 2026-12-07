package server

import (
	"encoding/json"
	"errors"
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
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, healthResponse{OK: true})
	})

	mux.HandleFunc("POST /api/pair", func(w http.ResponseWriter, r *http.Request) {
		var req pairRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid request body"})
			return
		}

		tok, err := authSvc.ExchangePIN(req.PIN)
		if err != nil {
			status := http.StatusUnauthorized
			if errors.Is(err, auth.ErrLockedOut) {
				status = http.StatusTooManyRequests
			}
			writeJSON(w, status, errorResponse{Error: err.Error()})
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
