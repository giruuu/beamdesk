package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/gorilla/websocket"
)

type peer struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (p *peer) writeMessage(messageType int, data []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.conn.WriteMessage(messageType, data)
}

type iceServer struct {
	URLs       string `json:"urls"`
	Username   string `json:"username,omitempty"`
	Credential string `json:"credential,omitempty"`
}

type relayOptions struct {
	Secret  string
	WebDir  string
	STUNURL string
	TURNURL string
	TURNUsr string
	TURNPwd string
}

type relayServer struct {
	mu       sync.Mutex
	rooms    map[string][]*peer
	upgrader websocket.Upgrader
	opts     relayOptions
}

func newRelayServer(opts relayOptions) *relayServer {
	return &relayServer{
		rooms:    make(map[string][]*peer),
		upgrader: websocket.Upgrader{CheckOrigin: relayOrigin},
		opts:     opts,
	}
}

// Agents omit Origin. Browsers must supply a single HTTP(S) origin matching
// the external authority. HTTPS may terminate at a reverse proxy.
func relayOrigin(r *http.Request) bool {
	origins := r.Header.Values("Origin")
	if len(origins) == 0 {
		return true
	}
	return len(origins) == 1 && r.Host != "" &&
		(strings.EqualFold(origins[0], "https://"+r.Host) ||
			(r.TLS == nil && strings.EqualFold(origins[0], "http://"+r.Host)))
}

func validSecret(values []string, expected string) bool {
	if len(values) != 1 {
		return false
	}
	got, want := sha256.Sum256([]byte(values[0])), sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

func newRelayHandler() http.Handler {
	return newRelayHandlerWithOptions(relayOptions{})
}

func newRelayHandlerWithOptions(opts relayOptions) http.Handler {
	s := newRelayServer(opts)
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/api/ice", s.handleICE)
	mux.HandleFunc("/ws", s.handleWS)
	if opts.WebDir != "" {
		mux.Handle("/", http.FileServer(http.Dir(opts.WebDir)))
	}
	return mux
}

func (s *relayServer) handleICE(w http.ResponseWriter, r *http.Request) {
	stun := s.opts.STUNURL
	if stun == "" {
		stun = "stun:stun.l.google.com:19302"
	}
	servers := []iceServer{{URLs: stun}}
	if s.opts.TURNURL != "" {
		servers = append(servers, iceServer{
			URLs:       s.opts.TURNURL,
			Username:   s.opts.TURNUsr,
			Credential: s.opts.TURNPwd,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"iceServers": servers})
}

func (s *relayServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (s *relayServer) handleWS(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "invalid query", http.StatusBadRequest)
		return
	}
	roomID := strings.TrimSpace(query.Get("room"))
	if roomID == "" {
		http.Error(w, "missing room query parameter", http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	roomPeers := s.rooms[roomID]
	if len(roomPeers) == 0 && s.opts.Secret != "" {
		// Older clients use a query parameter. Never log the request URL
		// or allow a query value to override an explicit header.
		values := r.Header.Values("X-Relay-Secret")
		if len(values) == 0 {
			values = query["secret"]
		}
		if !validSecret(values, s.opts.Secret) {
			s.mu.Unlock()
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	if len(roomPeers) >= 2 {
		s.mu.Unlock()
		http.Error(w, "room is full", http.StatusConflict)
		return
	}

	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.mu.Unlock()
		return
	}

	p := &peer{conn: conn}
	s.rooms[roomID] = append(s.rooms[roomID], p)
	s.mu.Unlock()

	defer func() {
		s.removePeer(roomID, p)
		_ = conn.Close()
	}()

	for {
		msgType, data, err := conn.ReadMessage()
		if err != nil {
			break
		}
		if msgType != websocket.TextMessage && msgType != websocket.BinaryMessage {
			continue
		}
		s.broadcast(roomID, p, msgType, data)
	}
}

func (s *relayServer) broadcast(roomID string, sender *peer, msgType int, data []byte) {
	s.mu.Lock()
	peers := make([]*peer, 0, len(s.rooms[roomID]))
	for _, p := range s.rooms[roomID] {
		if p != sender {
			peers = append(peers, p)
		}
	}
	s.mu.Unlock()

	for _, p := range peers {
		_ = p.writeMessage(msgType, data)
	}
}

func (s *relayServer) removePeer(roomID string, target *peer) {
	s.mu.Lock()
	defer s.mu.Unlock()

	peers := s.rooms[roomID]
	for i, p := range peers {
		if p == target {
			s.rooms[roomID] = append(peers[:i], peers[i+1:]...)
			break
		}
	}
	if len(s.rooms[roomID]) == 0 {
		delete(s.rooms, roomID)
	}
}

func parseFlags(f *flag.FlagSet, args []string) (string, relayOptions, error) {
	var opts relayOptions
	port := f.String("port", os.Getenv("PORT"), "Listen port (default 8080)")
	f.StringVar(&opts.Secret, "secret", strings.TrimSpace(os.Getenv("RELAY_SECRET")), "Room creation secret")
	f.StringVar(&opts.WebDir, "web-dir", strings.TrimSpace(os.Getenv("WEB_DIR")), "Optional directory to serve static PWA files")
	f.StringVar(&opts.STUNURL, "stun", strings.TrimSpace(os.Getenv("STUN_URL")), "STUN server URL")
	f.StringVar(&opts.TURNURL, "turn", strings.TrimSpace(os.Getenv("TURN_URL")), "TURN server URL")
	f.StringVar(&opts.TURNUsr, "turn-user", strings.TrimSpace(os.Getenv("TURN_USER")), "TURN username")
	f.StringVar(&opts.TURNPwd, "turn-pass", strings.TrimSpace(os.Getenv("TURN_PASS")), "TURN password")
	// Keep environment credentials out of --help.
	f.Lookup("secret").DefValue = ""
	f.Lookup("turn-pass").DefValue = ""
	if err := f.Parse(args); err != nil {
		return "", opts, err
	}
	addr := strings.TrimPrefix(strings.TrimSpace(*port), ":")
	if addr == "" {
		addr = "8080"
	}
	return ":" + addr, opts, nil
}

func main() {
	addr, opts, err := parseFlags(flag.CommandLine, os.Args[1:])
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("beamdesk relay listening on %s", addr)
	if err := http.ListenAndServe(addr, newRelayHandlerWithOptions(opts)); err != nil {
		log.Fatal(err)
	}
}
