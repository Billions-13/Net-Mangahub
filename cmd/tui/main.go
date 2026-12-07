// Command tui is the MangaHub terminal client.
package main

import (
	"flag"
	"fmt"
	"os"

	"mangahub/internal/tui"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	var cfg tui.Config
	flag.StringVar(&cfg.APIURL, "api", env("MANGAHUB_API_URL", "http://127.0.0.1:8080"), "backend HTTP base URL")
	flag.StringVar(&cfg.TCPAddr, "tcp", env("MANGAHUB_TCP_ADDR", "127.0.0.1:9090"), "progress sync address")
	flag.StringVar(&cfg.UDPAddr, "udp", env("MANGAHUB_UDP_ADDR", "127.0.0.1:9091"), "notification address")
	flag.Parse()

	if err := tui.New(cfg).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "tui:", err)
		os.Exit(1)
	}
}
