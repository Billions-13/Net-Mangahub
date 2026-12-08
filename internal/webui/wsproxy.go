package webui

import (
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

const (
	wsPingEvery = 25 * time.Second
	wsPongWait  = 60 * time.Second
	wsReadLimit = 8192
)

// The default CheckOrigin only accepts a browser Origin equal to the Host, so
// another website cannot open this socket with the visitor's token.
var browserUpgrader = websocket.Upgrader{}

// proxyWebSocket connects the browser to the backend chat hub.
func (s *Server) proxyWebSocket(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "token required"})
		return
	}
	backend, resp, err := websocket.DefaultDialer.DialContext(r.Context(), s.wsURL,
		http.Header{"Authorization": {"Bearer " + token}})
	if err != nil {
		status := http.StatusBadGateway
		if resp != nil && resp.StatusCode == http.StatusUnauthorized {
			status = http.StatusUnauthorized
		}
		writeJSON(w, status, map[string]string{"error": "chat unavailable"})
		return
	}
	browser, err := browserUpgrader.Upgrade(w, r, nil)
	if err != nil {
		_ = backend.Close() // Upgrade already answered the browser
		return
	}
	defer browser.Close()
	defer backend.Close()
	browser.SetReadLimit(wsReadLimit)

	extend := func() { _ = browser.SetReadDeadline(time.Now().Add(wsPongWait)) }
	extend()
	browser.SetPongHandler(func(string) error { extend(); return nil })

	done := make(chan struct{}, 2)
	pump := func(dst, src *websocket.Conn, refresh bool) {
		defer func() { done <- struct{}{} }()
		for {
			kind, data, err := src.ReadMessage()
			if err != nil {
				return
			}
			if refresh {
				extend()
			}
			_ = dst.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if dst.WriteMessage(kind, data) != nil {
				return
			}
		}
	}
	go pump(backend, browser, true)
	go pump(browser, backend, false)

	ticker := time.NewTicker(wsPingEvery)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if browser.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
				return
			}
		}
	}
}
