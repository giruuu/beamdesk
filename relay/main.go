package main

import (
	"log"
	"net/http"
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

type relayServer struct {
	mu       sync.Mutex
	rooms    map[string][]*peer
	upgrader websocket.Upgrader
}

func newRelayServer() *relayServer {
	return &relayServer{
		rooms: make(map[string][]*peer),
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				return true
			},
		},
	}
}

func newRelayHandler() http.Handler {
	s := newRelayServer()
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/ws", s.handleWS)
	return mux
}

func (s *relayServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (s *relayServer) handleWS(w http.ResponseWriter, r *http.Request) {
	roomID := strings.TrimSpace(r.URL.Query().Get("room"))
	if roomID == "" {
		http.Error(w, "missing room query parameter", http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	if len(s.rooms[roomID]) >= 2 {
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

func main() {
	addr := ":8080"
	if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
		if strings.HasPrefix(port, ":") {
			addr = port
		} else {
			addr = ":" + port
		}
	}

	log.Printf("beamdesk relay listening on %s", addr)
	if err := http.ListenAndServe(addr, newRelayHandler()); err != nil {
		log.Fatal(err)
	}
}
