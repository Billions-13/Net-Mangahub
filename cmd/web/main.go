// Command web serves the MangaHub web client. Start the catalog and backend first.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"

	"mangahub/internal/webui"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	listen := flag.String("listen", env("MANGAHUB_WEB_ADDR", "127.0.0.1:3000"), "address of the web client")
	var cfg webui.Config
	flag.StringVar(&cfg.Backend, "api", env("MANGAHUB_API_URL", "http://127.0.0.1:8080"), "backend HTTP base URL")
	flag.StringVar(&cfg.TCPAddr, "tcp", env("MANGAHUB_TCP_ADDR", "127.0.0.1:9090"), "progress sync address")
	flag.StringVar(&cfg.UDPAddr, "udp", env("MANGAHUB_UDP_ADDR", "127.0.0.1:9091"), "notification address")
	flag.Parse()

	gateway, err := webui.New(cfg)
	if err != nil {
		log.Fatal(err)
	}
	// No WriteTimeout: it would cut the long-lived /events and /ws connections.
	srv := &http.Server{
		Addr:              *listen,
		Handler:           gateway.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
		_ = srv.Close() // streaming connections do not end by themselves
	}()

	log.Printf("MangaHub web client: http://%s  (backend %s)", *listen, cfg.Backend)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
