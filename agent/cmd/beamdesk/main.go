package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/giruuu/beamdesk/agent/internal/auth"
	"github.com/giruuu/beamdesk/agent/internal/capture"
	"github.com/giruuu/beamdesk/agent/internal/input"
	"github.com/giruuu/beamdesk/agent/internal/rtc"
	"github.com/giruuu/beamdesk/agent/internal/server"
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

func main() {
	port := flag.Int("port", 8443, "Listen port")
	fps := flag.Int("fps", 60, "Video capture frame rate")
	useTLS := flag.Bool("tls", false, "Serve over HTTPS with a self-signed certificate")
	webDir := flag.String("web-dir", "", "Optional directory to serve static web assets from (overrides embedded assets)")
	flag.Parse()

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
	wsHandler := rtc.NewSignalingHandler(authSvc, sourceFactory, inj, *fps)
	handler := server.NewHandler(authSvc, wsHandler, staticFS)

	scheme := "http"
	if *useTLS {
		scheme = "https"
	}
	url := fmt.Sprintf("%s://%s:%d/?pin=%s", scheme, primaryIP, *port, authSvc.PIN())
	fmt.Println("BeamDesk Agent")
	fmt.Printf("URL: %s\n", url)
	fmt.Printf("PIN: %s\n\n", authSvc.PIN())

	if qr, err := qrcode.New(url, qrcode.Low); err == nil {
		fmt.Println(qr.ToSmallString(false))
	} else {
		log.Printf("warning: failed to generate QR code: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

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
