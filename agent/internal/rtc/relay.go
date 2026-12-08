package rtc

import (
	"context"
	"log"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/giruuu/beamdesk/agent/internal/auth"
	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v4"
)

// RelayConfig configures an outbound WebSocket signaling connection to a relay.
type RelayConfig struct {
	RelayURL    string
	RoomID      string
	RelaySecret string
	Auth        *auth.Service
	PeerOpts    PeerOptions
}

// BuildRelayWSURL converts an http(s) or ws(s) relay base URL into a room WebSocket URL.
func BuildRelayWSURL(relayURL, roomID, secret string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(relayURL))
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	}
	if !strings.HasSuffix(u.Path, "/ws") {
		u.Path = strings.TrimRight(u.Path, "/") + "/ws"
	}
	q := u.Query()
	q.Set("room", roomID)
	if secret != "" {
		q.Set("secret", secret)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// RunRelayLoop maintains an authenticated signaling session through a public relay
// until ctx is cancelled.
func RunRelayLoop(ctx context.Context, cfg RelayConfig) {
	wsURL, err := BuildRelayWSURL(cfg.RelayURL, cfg.RoomID, cfg.RelaySecret)
	if err != nil {
		log.Printf("invalid relay url: %v", err)
		return
	}

	for {
		if ctx.Err() != nil {
			return
		}
		if err := runSingleRelayConn(ctx, wsURL, cfg); err != nil && ctx.Err() == nil {
			log.Printf("relay connection closed (%v); reconnecting in 2s...", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func runSingleRelayConn(ctx context.Context, wsURL string, cfg RelayConfig) error {
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return err
	}
	log.Printf("connected to signaling relay (room=%s)", cfg.RoomID)
	defer conn.Close()

	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	var writeMu sync.Mutex
	writeJSON := func(msg signalMessage) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return conn.WriteJSON(msg)
	}

	authenticated := false
	var peer *Peer
	var pendingCandidates []webrtc.ICECandidateInit
	defer func() {
		if peer != nil {
			_ = peer.Close()
		}
	}()

	for {
		var msg signalMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return err
		}

		switch msg.Type {
		case "auth":
			if cfg.Auth == nil {
				_ = writeJSON(signalMessage{Type: "error", Error: "auth unavailable"})
				continue
			}
			if _, err := cfg.Auth.ExchangePIN(msg.PIN); err != nil {
				_ = writeJSON(signalMessage{Type: "error", Error: err.Error()})
				continue
			}
			authenticated = true
			if err := writeJSON(signalMessage{Type: "auth_ok"}); err != nil {
				return err
			}

		case "offer":
			if !authenticated {
				_ = writeJSON(signalMessage{Type: "error", Error: "authentication required"})
				continue
			}
			if peer != nil {
				_ = peer.Close()
				peer = nil
			}
			p, err := NewPeerWithOptions(ctx, cfg.PeerOpts)
			if err != nil {
				_ = writeJSON(signalMessage{Type: "error", Error: err.Error()})
				continue
			}
			peer = p

			peer.pc.OnICECandidate(func(c *webrtc.ICECandidate) {
				if c == nil {
					return
				}
				init := c.ToJSON()
				_ = writeJSON(signalMessage{Type: "candidate", Candidate: &init})
			})

			if err := peer.pc.SetRemoteDescription(webrtc.SessionDescription{
				Type: webrtc.SDPTypeOffer,
				SDP:  msg.SDP,
			}); err != nil {
				_ = writeJSON(signalMessage{Type: "error", Error: err.Error()})
				continue
			}

			for _, cand := range pendingCandidates {
				_ = peer.pc.AddICECandidate(cand)
			}
			pendingCandidates = nil

			answer, err := peer.pc.CreateAnswer(nil)
			if err != nil {
				_ = writeJSON(signalMessage{Type: "error", Error: err.Error()})
				continue
			}
			if err := peer.pc.SetLocalDescription(answer); err != nil {
				_ = writeJSON(signalMessage{Type: "error", Error: err.Error()})
				continue
			}
			if err := writeJSON(signalMessage{Type: "answer", SDP: answer.SDP}); err != nil {
				return err
			}

		case "candidate":
			if !authenticated || msg.Candidate == nil {
				continue
			}
			if peer != nil && peer.pc.RemoteDescription() != nil {
				if err := peer.pc.AddICECandidate(*msg.Candidate); err != nil {
					_ = writeJSON(signalMessage{Type: "error", Error: err.Error()})
				}
			} else {
				pendingCandidates = append(pendingCandidates, *msg.Candidate)
			}
		}
	}
}
