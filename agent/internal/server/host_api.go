package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/giruuu/beamdesk/agent/internal/auth"
	"github.com/giruuu/beamdesk/agent/internal/config"
	"github.com/giruuu/beamdesk/agent/internal/files"
	"github.com/giruuu/beamdesk/agent/internal/preflight"
	"github.com/skip2/go-qrcode"
)

func localHost(authority string) bool {
	host := authority
	if name, port, err := net.SplitHostPort(authority); err == nil {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return false
		}
		host = name
	} else if strings.HasPrefix(authority, "[") && strings.HasSuffix(authority, "]") {
		host = authority[1 : len(authority)-1]
	}
	if strings.HasPrefix(authority, "[") {
		ip, err := netip.ParseAddr(host)
		return err == nil && ip.Is6() && ip.Zone() == "" && ip.IsLoopback()
	}
	return host == "127.0.0.1" || strings.EqualFold(host, "localhost")
}

func validHostHeaders(r *http.Request) bool {
	remote, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		remote = r.RemoteAddr
	}
	if !net.ParseIP(remote).IsLoopback() || !localHost(r.Host) {
		return false
	}
	if origins := r.Header.Values("Origin"); len(origins) != 0 {
		scheme := "http://"
		if r.TLS != nil {
			scheme = "https://"
		}
		if len(origins) != 1 || !strings.EqualFold(origins[0], scheme+r.Host) {
			return false
		}
	}
	// Direct navigations (including the startup URL) have site "none".
	sites := r.Header.Values("Sec-Fetch-Site")
	return len(sites) == 0 || len(sites) == 1 && (sites[0] == "same-origin" ||
		(sites[0] == "none" && (r.Method == http.MethodGet || r.Method == http.MethodHead)))
}

func hostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !validHostHeaders(r) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost {
			mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if len(r.Header.Values("Content-Type")) != 1 || err != nil || mediaType != "application/json" {
				http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type HostStatus struct {
	FirstRun          bool                  `json:"firstRun"`
	PIN               string                `json:"pin"`
	LockedOut         bool                  `json:"lockedOut"`
	RemainingAttempts int                   `json:"remainingAttempts"`
	Port              int                   `json:"port"`
	Scheme            string                `json:"scheme"`
	SelectedIP        string                `json:"selectedIP"`
	CandidateIPs      []preflight.Candidate `json:"candidateIPs"`
	PairURL           string                `json:"pairURL"`
	RelayPairURL      string                `json:"relayPairURL"`
	ShareDir          string                `json:"shareDir"`
	ConfigPath        string                `json:"configPath"`
	RestartRequired   bool                  `json:"restartRequired"`
	Preflight         preflight.Status      `json:"preflight"`
	Config            publicConfig          `json:"config"`
}

type publicConfig struct {
	config.Settings
	RelaySecretSet bool `json:"relaySecretSet"`
	TURNPassSet    bool `json:"turnPassSet"`
}

// Host keeps listener settings fixed while each new peer takes a consistent
// snapshot of the current capture and file sharing settings.
type Host struct {
	mu           sync.RWMutex
	cfg          config.Config
	saved        config.Config
	store        *files.Store
	running      config.Settings
	port         int
	path, roomID string
	discover     func() []preflight.Candidate
}

// NewHost receives both the file settings and the effective startup settings.
// Temporary environment and flag overrides must not leak into partial saves.
func NewHost(saved, cfg config.Config, path string, port int, roomID string) (*Host, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	store, err := files.NewStore(cfg.ShareDir)
	if err != nil {
		return nil, err
	}
	return &Host{
		saved: saved, cfg: cfg, store: store, running: cfg.Settings,
		port: port, path: path, roomID: roomID, discover: preflight.DiscoverLANIPs,
	}, nil
}

func (h *Host) Current() (config.Config, *files.Store) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.cfg, h.store
}

func (s HostStatus) lanURL(ip string) string {
	return fmt.Sprintf("%s://%s:%d/?pin=%s", s.Scheme, ip, s.Port, s.PIN)
}

func (h *Host) Status(svc *auth.Service) HostStatus {
	cfg, _ := h.Current()
	attempts := svc.RemainingAttempts()
	s := HostStatus{
		FirstRun:          !cfg.FirstRunCompleted,
		PIN:               svc.PIN(),
		LockedOut:         attempts == 0,
		RemainingAttempts: attempts,
		Port:              h.port,
		Scheme:            "http",
		SelectedIP:        "127.0.0.1",
		CandidateIPs:      h.discover(),
		ShareDir:          cfg.ShareDir,
		ConfigPath:        h.path,
		RestartRequired:   cfg.Port != h.running.Port || cfg.TLS != h.running.TLS || cfg.RelayURL != h.running.RelayURL,
		Preflight:         preflight.Check(),
		Config:            publicConfig{cfg.Settings, cfg.RelaySecret != "", cfg.TURNPass != ""},
	}
	if h.running.TLS {
		s.Scheme = "https"
	}
	for i, c := range s.CandidateIPs {
		if i == 0 || c.IP == cfg.PreferredIP {
			s.SelectedIP = c.IP
		}
	}
	s.PairURL = s.lanURL(s.SelectedIP)
	if h.running.RelayURL != "" && h.roomID != "" {
		u, _ := url.Parse(h.running.RelayURL)
		if u.Scheme == "ws" {
			u.Scheme = "http"
		} else if u.Scheme == "wss" {
			u.Scheme = "https"
		}
		u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/ws") + "/"
		u.RawQuery = "room=" + url.QueryEscape(h.roomID) + "&pin=" + s.PIN
		s.RelayPairURL = u.String()
	}
	return s
}

type configUpdate struct {
	config.Config
	ClearRelaySecret bool `json:"clearRelaySecret"`
	ClearTURNPass    bool `json:"clearTurnPass"`
}

func applyUpdate(base config.Config, data json.RawMessage) (config.Config, error) {
	// Decode over existing values so omitted fields are preserved.
	patch := configUpdate{Config: base}
	if err := json.Unmarshal(data, &patch); err != nil {
		return base, errors.New("invalid settings")
	}
	if patch.ClearRelaySecret {
		patch.RelaySecret = ""
	} else if patch.RelaySecret == "" {
		patch.RelaySecret = base.RelaySecret
	}
	if patch.ClearTURNPass {
		patch.TURNPass = ""
	} else if patch.TURNPass == "" {
		patch.TURNPass = base.TURNPass
	}
	return patch.Config, nil
}

func (h *Host) update(data json.RawMessage) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	next, err := applyUpdate(h.cfg, data)
	if err != nil {
		return err
	}
	if err := next.Validate(); err != nil {
		return err
	}
	saved, err := applyUpdate(h.saved, data)
	if err != nil {
		return err
	}
	if saved.ShareDir != h.saved.ShareDir {
		saved.ShareDir = next.ShareDir
	}
	store, err := files.NewStore(next.ShareDir)
	if err != nil {
		return err
	}
	if err := saved.Save(h.path); err != nil {
		return err
	}
	h.saved, h.cfg, h.store = saved, next, store
	return nil
}

func registerHost(mux *http.ServeMux, h *Host, svc *auth.Service, staticFS fs.FS) {
	page := hostGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if staticFS == nil {
			http.NotFound(w, r)
			return
		}
		data, err := fs.ReadFile(staticFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(data)
	}))
	mux.Handle("/host", page)
	mux.Handle("/host/{$}", page)
	api := http.NewServeMux()
	mux.Handle("/api/host/", hostGuard(api))
	if h == nil {
		return
	}

	api.HandleFunc("GET /api/host/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, h.Status(svc))
	})
	api.HandleFunc("POST /api/host/config", func(w http.ResponseWriter, r *http.Request) {
		var data json.RawMessage
		if !readObject(w, r, &data) {
			return
		}
		if err := h.update(data); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{err.Error()})
			return
		}
		s := h.Status(svc)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restartRequired": s.RestartRequired, "status": s})
	})
	api.HandleFunc("POST /api/host/permissions", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Target string `json:"target"`
		}
		if !readObject(w, r, &req) {
			return
		}
		if req.Target != "accessibility" && req.Target != "screen_recording" {
			writeJSON(w, http.StatusBadRequest, errorResponse{"invalid permission target"})
			return
		}
		preflight.Request(req.Target)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "preflight": preflight.Check()})
	})
	api.HandleFunc("POST /api/host/reset-pin", func(w http.ResponseWriter, r *http.Request) {
		if r.Body != http.NoBody && !readObject(w, r, &struct{}{}) {
			return
		}
		if _, err := svc.ResetPIN(); err != nil {
			writeJSON(w, http.StatusInternalServerError, errorResponse{"could not generate a PIN"})
			return
		}
		s := h.Status(svc)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pin": s.PIN, "pairURL": s.PairURL, "relayPairURL": s.RelayPairURL, "status": s})
	})
	api.HandleFunc("GET /api/host/qr.png", func(w http.ResponseWriter, r *http.Request) {
		s := h.Status(svc)
		target := s.RelayPairURL
		if target == "" {
			target = s.PairURL
		}
		query, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{"invalid query"})
			return
		}
		if ips, provided := query["ip"]; provided {
			target = ""
			for _, c := range s.CandidateIPs {
				if len(ips) == 1 && c.IP == ips[0] {
					target = s.lanURL(c.IP)
					break
				}
			}
			if target == "" {
				writeJSON(w, http.StatusBadRequest, errorResponse{"unknown LAN address"})
				return
			}
		}
		data, err := qrcode.Encode(target, qrcode.Medium, 320)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, errorResponse{"could not generate QR code"})
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(data)
	})
}
