package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/giruuu/beamdesk/agent/internal/auth"
	"github.com/giruuu/beamdesk/agent/internal/capture"
	"github.com/giruuu/beamdesk/agent/internal/files"
	"github.com/giruuu/beamdesk/agent/internal/input"
	"github.com/giruuu/beamdesk/agent/internal/rtc"
	"github.com/giruuu/beamdesk/agent/internal/server"
	"github.com/pion/webrtc/v4"
	"github.com/skip2/go-qrcode"
)

func localIPv4Addrs() []net.IP {
	var ips []net.IP
	ifaces, err := net.Interfaces()
	if err != nil {
		return ips
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			if ip4 := ip.To4(); ip4 != nil {
				ips = append(ips, ip4)
			}
		}
	}
	return ips
}

func randomRoomID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("room-%d", time.Now().Unix())
	}
	return hex.EncodeToString(b)
}

func main() {
	port := flag.Int("port", 8443, "Listen port")
	fps := flag.Int("fps", 60, "Video capture frame rate")
	useTLS := flag.Bool("tls", false, "Serve over HTTPS with a self-signed certificate")
	webDir := flag.String("web-dir", "", "Optional directory to serve static web assets from (overrides embedded assets)")
	shareDir := flag.String("share-dir", "", "Directory for file uploads and downloads (default ~/Downloads/BeamDesk)")
	relayURL := flag.String("relay", "", "Optional internet signaling relay URL (e.g. https://relay.example.com)")
	relaySecret := flag.String("relay-secret", "", "Optional relay secret if required by the relay server")
	stunURL := flag.String("stun", "stun:stun.l.google.com:19302", "STUN server URL")
	turnURL := flag.String("turn", "", "Optional TURN server URL (e.g. turn:host:3478)")
	turnUser := flag.String("turn-user", "", "Optional TURN username")
	turnPass := flag.String("turn-pass", "", "Optional TURN password")
	flag.Parse()

	if *shareDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			*shareDir = "./BeamDeskFiles"
		} else {
			*shareDir = filepath.Join(home, "Downloads", "BeamDesk")
		}
	}
	fileStore, err := files.NewStore(*shareDir)
	if err != nil {
		log.Fatalf("initialize file store: %v", err)
	}

	ips := localIPv4Addrs()
	primaryIP := "127.0.0.1"
	if len(ips) > 0 {
		primaryIP = ips[0].String()
	}

	authSvc, err := auth.NewService()
	if err != nil {
		log.Fatalf("initialize auth service: %v", err)
	}

	var staticFS fs.FS
	if *webDir != "" {
		staticFS = os.DirFS(*webDir)
	} else {
		staticFS, err = embeddedWebFS()
		if err != nil {
			log.Fatalf("load embedded web assets: %v", err)
		}
	}

	inj := input.NewInjector()
	sourceFactory := func() capture.VideoSource {
		return capture.NewFFmpegSource(*fps)
	}
	wsHandler := rtc.NewSignalingHandler(authSvc, sourceFactory, inj, *fps, fileStore)
	handler := server.NewHandler(authSvc, wsHandler, staticFS)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	scheme := "http"
	if *useTLS {
		scheme = "https"
	}
	url := fmt.Sprintf("%s://%s:%d/?pin=%s", scheme, primaryIP, *port, authSvc.PIN())
	fmt.Println("BeamDesk Agent")
	fmt.Printf("LAN URL:    %s\n", url)
	fmt.Printf("PIN:        %s\n", authSvc.PIN())
	fmt.Printf("Files Dir:  %s\n", fileStore.BaseDir())

	qrTarget := url
	if *relayURL != "" {
		roomID := randomRoomID()
		var iceServers []webrtc.ICEServer
		if *stunURL != "" {
			iceServers = append(iceServers, webrtc.ICEServer{URLs: []string{*stunURL}})
		}
		if *turnURL != "" {
			iceServers = append(iceServers, webrtc.ICEServer{
				URLs:       []string{*turnURL},
				Username:   *turnUser,
				Credential: *turnPass,
			})
		}

		go rtc.RunRelayLoop(ctx, rtc.RelayConfig{
			RelayURL:    *relayURL,
			RoomID:      roomID,
			RelaySecret: *relaySecret,
			Auth:        authSvc,
			PeerOpts: rtc.PeerOptions{
				SourceFactory: sourceFactory,
				Injector:      inj,
				FPS:           *fps,
				ICEServers:    iceServers,
				FileStore:     fileStore,
			},
		})

		httpRelay := strings.Replace(strings.Replace(*relayURL, "wss://", "https://", 1), "ws://", "http://", 1)
		httpRelay = strings.TrimRight(httpRelay, "/")
		relayShareURL := fmt.Sprintf("%s/?room=%s&pin=%s", httpRelay, roomID, authSvc.PIN())
		fmt.Printf("Relay URL:  %s\n", relayShareURL)
		qrTarget = relayShareURL
	}
	fmt.Println()

	if qr, err := qrcode.New(qrTarget, qrcode.Low); err == nil {
		fmt.Println(qr.ToSmallString(false))
	} else {
		log.Printf("warning: failed to generate QR code: %v", err)
	}

	srv := &http.Server{
		Addr:        fmt.Sprintf(":%d", *port),
		Handler:     handler,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	if *useTLS {
		certIPs := append([]net.IP{net.ParseIP("127.0.0.1")}, ips...)
		cert, err := server.GenerateSelfSignedCert(certIPs)
		if err != nil {
			log.Fatalf("generate TLS certificate: %v", err)
		}
		srv.TLSConfig = &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		}
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	log.Printf("listening on %s://0.0.0.0:%d", scheme, *port)
	if *useTLS {
		err = srv.ListenAndServeTLS("", "")
	} else {
		err = srv.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server error: %v", err)
	}
}
