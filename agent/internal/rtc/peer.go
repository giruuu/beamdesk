package rtc

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/giruuu/beamdesk/agent/internal/capture"
	"github.com/giruuu/beamdesk/agent/internal/files"
	"github.com/giruuu/beamdesk/agent/internal/input"
	"github.com/pion/interceptor"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// Peer wraps a WebRTC PeerConnection that streams H.264 video from a VideoSource
// and forwards remote input events from the "input" DataChannel to an Injector.
type Peer struct {
	pc     *webrtc.PeerConnection
	cancel context.CancelFunc
}

// PeerOptions configures a WebRTC PeerConnection.
type PeerOptions struct {
	SourceFactory func() capture.VideoSource
	Injector      input.Injector
	FPS           int
	ICEServers    []webrtc.ICEServer
	FileStore     *files.Store
	OnError       func(code, message string)
}

// NewPeer creates a configured WebRTC PeerConnection with default options.
func NewPeer(
	ctx context.Context,
	sourceFactory func() capture.VideoSource,
	inj input.Injector,
	fps int,
) (*Peer, error) {
	return NewPeerWithOptions(ctx, PeerOptions{
		SourceFactory: sourceFactory,
		Injector:      inj,
		FPS:           fps,
	})
}

// NewPeerWithOptions creates a configured WebRTC PeerConnection with H.264 video,
// "input" DataChannel, optional "file" DataChannel, and ICE servers.
func NewPeerWithOptions(ctx context.Context, opts PeerOptions) (*Peer, error) {
	fps := opts.FPS
	if fps <= 0 {
		fps = 60
	}
	sourceFactory := opts.SourceFactory
	inj := opts.Injector

	m := &webrtc.MediaEngine{}
	feedback := []webrtc.RTCPFeedback{
		{Type: "nack"},
		{Type: "nack", Parameter: "pli"},
		{Type: "ccm", Parameter: "fir"},
	}
	for _, pt := range []struct {
		fmtp string
		pt   webrtc.PayloadType
	}{
		{"level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f", 102},
		{"level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42001f", 104},
	} {
		if err := m.RegisterCodec(webrtc.RTPCodecParameters{
			RTPCodecCapability: webrtc.RTPCodecCapability{
				MimeType:     webrtc.MimeTypeH264,
				ClockRate:    90000,
				SDPFmtpLine:  pt.fmtp,
				RTCPFeedback: feedback,
			},
			PayloadType: pt.pt,
		}, webrtc.RTPCodecTypeVideo); err != nil {
			return nil, fmt.Errorf("register h264 codec: %w", err)
		}
	}

	ir := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(m, ir); err != nil {
		return nil, fmt.Errorf("register interceptors: %w", err)
	}

	api := webrtc.NewAPI(
		webrtc.WithMediaEngine(m),
		webrtc.WithInterceptorRegistry(ir),
	)
	pc, err := api.NewPeerConnection(webrtc.Configuration{
		ICEServers: opts.ICEServers,
	})
	if err != nil {
		return nil, fmt.Errorf("create peer connection: %w", err)
	}

	videoTrack, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264},
		"video",
		"beamdesk",
	)
	if err != nil {
		_ = pc.Close()
		return nil, fmt.Errorf("create video track: %w", err)
	}

	if _, err := pc.AddTrack(videoTrack); err != nil {
		_ = pc.Close()
		return nil, fmt.Errorf("add video track: %w", err)
	}

	peerCtx, cancel := context.WithCancel(ctx)
	p := &Peer{
		pc:     pc,
		cancel: cancel,
	}

	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		switch dc.Label() {
		case "file":
			log.Printf("file data channel opened")
			files.AttachDataChannel(dc, opts.FileStore)
			return
		case "input":
			// handled below
		default:
			return
		}
		dc.OnOpen(func() {
			log.Printf("input data channel opened")
		})
		var firstInput sync.Once
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			if inj == nil {
				return
			}
			ev, err := input.ParseEvent(msg.Data)
			if err != nil {
				log.Printf("parse input event error: %v", err)
				return
			}
			firstInput.Do(func() {
				log.Printf("receiving input events (first: %s)", ev.Type)
			})
			if err := inj.Inject(ev); err != nil {
				log.Printf("inject input error (%s): %v", ev.Type, err)
			}
		})
	})

	var startOnce sync.Once
	frameDuration := time.Second / time.Duration(fps)

	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		log.Printf("webrtc state: %s", state.String())
		switch state {
		case webrtc.PeerConnectionStateConnected:
			if sourceFactory == nil {
				return
			}
			startOnce.Do(func() {
				go streamVideo(peerCtx, sourceFactory(), videoTrack, frameDuration, opts.OnError)
			})
		case webrtc.PeerConnectionStateFailed,
			webrtc.PeerConnectionStateClosed,
			webrtc.PeerConnectionStateDisconnected:
			cancel()
		}
	})

	return p, nil
}

func streamVideo(
	ctx context.Context,
	src capture.VideoSource,
	track *webrtc.TrackLocalStaticSample,
	frameDuration time.Duration,
	onError func(code, message string),
) {
	captureFailed := func() {
		if ctx.Err() == nil && onError != nil {
			onError("capture_failed", "Connected, but your computer couldn't start screen sharing yet. Check the BeamDesk setup page on your computer (FFmpeg / Screen Recording permission).")
		}
	}
	if src == nil {
		captureFailed()
		return
	}
	ch, err := src.Start(ctx)
	if err != nil {
		log.Printf("video source start error: %v", err)
		captureFailed()
		return
	}

	startCode := []byte{0x00, 0x00, 0x00, 0x01}
	var frameBuf []byte
	var lastSPS, lastPPS []byte
	var hasSPS, hasPPS bool
	frames := 0
	for {
		select {
		case <-ctx.Done():
			return
		case nal, ok := <-ch:
			if !ok {
				if frames == 0 {
					captureFailed()
				}
				return
			}
			if len(nal) == 0 {
				continue
			}

			nalType := nal[0] & 0x1f
			if nalType == 7 {
				lastSPS = append(lastSPS[:0], nal...)
				hasSPS = true
			} else if nalType == 8 {
				lastPPS = append(lastPPS[:0], nal...)
				hasPPS = true
			}

			// Ensure every IDR keyframe carries SPS+PPS even if the encoder only emits them once.
			if nalType == 5 {
				if !hasSPS && len(lastSPS) > 0 {
					frameBuf = append(frameBuf, startCode...)
					frameBuf = append(frameBuf, lastSPS...)
				}
				if !hasPPS && len(lastPPS) > 0 {
					frameBuf = append(frameBuf, startCode...)
					frameBuf = append(frameBuf, lastPPS...)
				}
			}

			frameBuf = append(frameBuf, startCode...)
			frameBuf = append(frameBuf, nal...)

			if nalType >= 6 && nalType <= 9 {
				// Accumulate SPS/PPS/SEI/AUD with the upcoming VCL slice into one Access Unit.
				continue
			}

			if err := track.WriteSample(media.Sample{
				Data:     frameBuf,
				Duration: frameDuration,
			}); err != nil {
				log.Printf("write video sample error: %v", err)
				return
			}
			frameBuf = frameBuf[:0]
			hasSPS = false
			hasPPS = false
			frames++
			if frames == 1 {
				log.Printf("streaming H.264 video frames to peer")
			}
		}
	}
}

// Close cancels the video stream and closes the underlying PeerConnection.
func (p *Peer) Close() error {
	p.cancel()
	return p.pc.Close()
}
