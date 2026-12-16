package rtc

import (
	"log"
	"net/http"
	"sync"

	"github.com/giruuu/beamdesk/agent/internal/auth"
	"github.com/giruuu/beamdesk/agent/internal/capture"
	"github.com/giruuu/beamdesk/agent/internal/files"
	"github.com/giruuu/beamdesk/agent/internal/input"
	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v4"
)

type signalMessage struct {
	Code      string                   `json:"code,omitempty"`
	Type      string                   `json:"type"`
	PIN       string                   `json:"pin,omitempty"`
	SDP       string                   `json:"sdp,omitempty"`
	Candidate *webrtc.ICECandidateInit `json:"candidate,omitempty"`
	Error     string                   `json:"error,omitempty"`
}

// Gorilla's default CheckOrigin requires a matching host when Origin is set.
var wsUpgrader websocket.Upgrader

func signalError(write func(signalMessage) error) func(string, string) {
	return func(code, message string) { _ = write(signalMessage{Type: "error", Code: code, Error: message}) }
}

// NewSignalingHandler returns an http.Handler that authenticates WebSocket
// connections via ?token= and exchanges WebRTC SDP/ICE signaling messages.
func NewSignalingHandler(
	authSvc *auth.Service,
	sourceFactory func() capture.VideoSource,
	inj input.Injector,
	fps int,
	fileStore ...*files.Store,
) http.Handler {
	var fs *files.Store
	if len(fileStore) > 0 {
		fs = fileStore[0]
	}
	return NewSignalingHandlerWithOptions(authSvc, func() PeerOptions {
		return PeerOptions{SourceFactory: sourceFactory, Injector: inj, FPS: fps, FileStore: fs}
	})
}

// NewSignalingHandlerWithOptions snapshots live settings for each offer.
func NewSignalingHandlerWithOptions(authSvc *auth.Service, options func() PeerOptions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.URL.Query().Get("token")
		if authSvc == nil || !authSvc.ValidateToken(token) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		conn, err := wsUpgrader.Upgrade(w, r, nil)
		if err != nil {
			log.Printf("ws upgrade error: %v", err)
			return
		}
		log.Printf("ws signaling connected from %s", r.RemoteAddr)
		defer conn.Close()

		var writeMu sync.Mutex
		writeJSON := func(msg signalMessage) error {
			writeMu.Lock()
			defer writeMu.Unlock()
			return conn.WriteJSON(msg)
		}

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
				return
			}

			switch msg.Type {
			case "offer":
				if peer != nil {
					_ = peer.Close()
					peer = nil
				}

				opts := options()
				opts.OnError = signalError(writeJSON)
				p, err := NewPeerWithOptions(r.Context(), opts)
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
					_ = writeJSON(signalMessage{
						Type:      "candidate",
						Candidate: &init,
					})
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

				if err := writeJSON(signalMessage{
					Type: "answer",
					SDP:  answer.SDP,
				}); err != nil {
					return
				}

			case "candidate":
				if msg.Candidate == nil {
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
	})
}
