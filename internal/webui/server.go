// Package webui serves the MangaHub web client and bridges what a browser
// cannot do itself. Browsers speak only HTTP and WebSocket, and a browser
// WebSocket cannot set an Authorization header. The gateway therefore:
//
//   - serves the static page and proxies /api/ to the backend (same origin, so no CORS);
//   - proxies /ws to the backend and adds the Bearer header from ?token=;
//   - turns the backend's TCP progress events and UDP chapter alerts into a
//     Server-Sent Events stream at /events.
//
// The backend is not modified. The token travels in the query string of /ws
// and /events, so the gateway never logs URLs and sends Referrer-Policy: no-referrer.
package webui

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httputil"
	"net/url"
)

//go:embed static
var staticFiles embed.FS

// Config holds backend addresses.
type Config struct {
	Backend string // http://127.0.0.1:8080
	TCPAddr string // 127.0.0.1:9090
	UDPAddr string // 127.0.0.1:9091
}

// Server is the gateway.
type Server struct {
	cfg   Config
	api   *httputil.ReverseProxy
	wsURL string
}

// New validates the configuration.
func New(cfg Config) (*Server, error) {
	base, err := url.Parse(cfg.Backend)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, errors.New("webui: backend must be an http(s) URL")
	}
	if cfg.TCPAddr == "" || cfg.UDPAddr == "" {
		return nil, errors.New("webui: TCP and UDP addresses are required")
	}
	ws := *base
	ws.Scheme = map[string]string{"http": "ws", "https": "wss"}[base.Scheme]
	ws.Path = "/ws"

	proxy := httputil.NewSingleHostReverseProxy(base)
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "backend unreachable"})
	}
	return &Server{cfg: cfg, api: proxy, wsURL: ws.String()}, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Handler returns the complete HTTP handler.
func (s *Server) Handler() http.Handler {
	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err) // the directory is embedded at build time
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", s.api)
	mux.HandleFunc("/ws", s.proxyWebSocket)
	mux.HandleFunc("/events", s.events)
	mux.Handle("/", http.FileServer(http.FS(static)))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy",
			"default-src 'self'; connect-src 'self' ws: wss:; img-src 'self' data:; style-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		if r.URL.Path == "/" || r.URL.Path == "/index.html" || r.URL.Path == "/app.js" || r.URL.Path == "/style.css" {
			h.Set("Cache-Control", "no-cache")
		}
		mux.ServeHTTP(w, r)
	})
}
