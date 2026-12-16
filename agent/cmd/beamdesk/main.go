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
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/giruuu/beamdesk/agent/internal/auth"
	"github.com/giruuu/beamdesk/agent/internal/capture"
	"github.com/giruuu/beamdesk/agent/internal/config"
	"github.com/giruuu/beamdesk/agent/internal/input"
	"github.com/giruuu/beamdesk/agent/internal/preflight"
	"github.com/giruuu/beamdesk/agent/internal/rtc"
	"github.com/giruuu/beamdesk/agent/internal/server"
	"github.com/pion/webrtc/v4"
	"github.com/skip2/go-qrcode"
)

func randomRoomID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("room-%d", time.Now().Unix())
	}
	return hex.EncodeToString(b)
}

func openBrowser(target string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("/usr/bin/open", target).Run()
	case "windows":
		system := filepath.Join(os.Getenv("SystemRoot"), "System32")
		if !filepath.IsAbs(system) {
			return errors.New("missing Windows system directory")
		}
		return exec.Command(filepath.Join(system, "rundll32.exe"), filepath.Join(system, "url.dll")+",FileProtocolHandler", target).Run()
	default:
		return exec.Command("xdg-open", target).Run()
	}
}

func staticAssets(dir string) (fs.FS, error) {
	if dir != "" {
		return os.DirFS(dir), nil
	}
	return embeddedWebFS()
}

func peerOptions(host *server.Host, inj input.Injector, relay bool) rtc.PeerOptions {
	cfg, store := host.Current()
	opts := rtc.PeerOptions{
		SourceFactory: func() capture.VideoSource { return capture.NewFFmpegSource(cfg.FPS) },
		Injector:      inj,
		FPS:           cfg.FPS,
		FileStore:     store,
	}
	if relay {
		if cfg.STUNURL != "" {
			opts.ICEServers = append(opts.ICEServers, webrtc.ICEServer{URLs: []string{cfg.STUNURL}})
		}
		if cfg.TURNURL != "" {
			opts.ICEServers = append(opts.ICEServers, webrtc.ICEServer{URLs: []string{cfg.TURNURL}, Username: cfg.TURNUser, Credential: cfg.TURNPass})
		}
	}
	return opts
}

func printPairing(s server.HostStatus, setup string) {
	fmt.Println("BeamDesk Agent")
	fmt.Printf("Setup URL:  %s\nLAN URL:    %s\nPIN:        %s\nFiles Dir:  %s\n", setup, s.PairURL, s.PIN, s.ShareDir)
	target := s.PairURL
	if s.RelayPairURL != "" {
		fmt.Printf("Relay URL:  %s\n", s.RelayPairURL)
		target = s.RelayPairURL
	}
	if qr, err := qrcode.New(target, qrcode.Low); err == nil {
		fmt.Println(qr.ToSmallString(false))
	} else {
		log.Printf("warning: failed to generate QR code: %v", err)
	}
}

func main() {
	path := flag.String("config", "", "Path to BeamDesk config.json")
	noOpen := flag.Bool("no-open", false, "Do not open the setup page on startup")
	webDir := flag.String("web-dir", "", "Optional directory to serve static web assets from")
	defaults := config.Defaults()
	defaults.BindFlags(flag.CommandLine)
	flag.Parse()

	var err error
	if *path == "" {
		*path, err = config.DefaultPath()
		if err != nil {
			log.Fatal(err)
		}
	}
	configPath, err := filepath.Abs(*path)
	if err != nil {
		log.Fatal(err)
	}
	saved, err := config.Read(configPath)
	if err != nil {
		log.Fatalf("load configuration: %v", err)
	}
	cfg := saved
	pinned, err := cfg.ApplyOverrides(flag.CommandLine)
	if err != nil {
		log.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		log.Fatal(err)
	}

	listener, err := preflight.Listen(cfg.Port, pinned)
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	if port != cfg.Port {
		log.Printf("port %d is busy, using %d", cfg.Port, port)
	}
	room := ""
	if cfg.RelayURL != "" {
		room = randomRoomID()
	}
	host, err := server.NewHost(saved, cfg, configPath, port, room)
	if err != nil {
		log.Fatalf("initialize host: %v", err)
	}
	svc, err := auth.NewService()
	if err != nil {
		log.Fatal(err)
	}
	assets, err := staticAssets(*webDir)
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	inj := input.NewInjector()
	ws := rtc.NewSignalingHandlerWithOptions(svc, func() rtc.PeerOptions { return peerOptions(host, inj, false) })
	srv := &http.Server{
		Handler:           server.NewHandlerWithHost(svc, ws, assets, host),
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 10 * time.Second,
	}

	status := host.Status(svc)
	if cfg.TLS {
		ips := []net.IP{net.ParseIP("127.0.0.1"), net.IPv6loopback}
		for _, c := range status.CandidateIPs {
			ips = append(ips, net.ParseIP(c.IP))
		}
		cert, err := server.GenerateSelfSignedCert(ips)
		if err != nil {
			log.Fatal(err)
		}
		srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	}
	if cfg.RelayURL != "" {
		go rtc.RunRelayLoop(ctx, rtc.RelayConfig{
			RelayURL: cfg.RelayURL,
			RoomID:   room,
			Auth:     svc,
			GetRelaySecret: func() string {
				current, _ := host.Current()
				// A newly configured relay's credentials must not be sent to the running relay.
				if current.RelayURL != cfg.RelayURL {
					return cfg.RelaySecret
				}
				return current.RelaySecret
			},
			GetPeerOptions: func() rtc.PeerOptions { return peerOptions(host, inj, true) },
		})
	}

	setup := fmt.Sprintf("%s://127.0.0.1:%d/host", status.Scheme, port)
	printPairing(status, setup)
	if cfg.AutoOpenBrowser && !*noOpen {
		go func() {
			if err := openBrowser(setup); err != nil {
				log.Printf("open %s manually: %v", setup, err)
			}
		}()
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	log.Printf("listening on %s://0.0.0.0:%d", status.Scheme, port)
	if cfg.TLS {
		err = srv.ServeTLS(listener, "", "")
	} else {
		err = srv.Serve(listener)
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server error: %v", err)
	}
}
