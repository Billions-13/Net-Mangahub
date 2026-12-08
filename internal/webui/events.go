package webui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	tcpclient "mangahub/internal/tcp/client"
	"mangahub/internal/udp"
)

type sseMessage struct {
	event string
	data  any
}

// events streams backend notifications to one browser tab.
//
//	event: tcp       {"state":"connected"}
//	event: udp       {"state":"subscribed"}
//	event: progress  {"manga_id":"...","chapter":3,"version":2}
//	event: chapter   {"manga_id":"...","title":"...","total_chapters":1200,"released_at":"..."}
//
// Each stream owns its own TCP connection and UDP socket, exactly like a TUI
// session, and closes them when the tab disconnects.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "token required"})
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
		return
	}
	ctx := r.Context()
	out := make(chan sseMessage, 64)
	push := func(event string, data any) {
		select {
		case out <- sseMessage{event, data}:
		default: // a stalled browser must never block the network callbacks
		}
	}
	state := func(event string) func(string) {
		return func(st string) { push(event, map[string]string{"state": st}) }
	}

	go tcpclient.Run(ctx, s.cfg.TCPAddr, token, tcpclient.Handlers{
		OnState: state("tcp"),
		OnProgress: func(e tcpclient.Event) {
			push("progress", map[string]any{"manga_id": e.MangaID, "chapter": e.Chapter, "version": e.Version})
		},
	}, tcpclient.Options{})

	uc, err := udp.NewClient(s.cfg.UDPAddr, token, udp.ClientHandlers{
		OnStatus: state("udp"),
		OnChapter: func(m udp.Message) {
			push("chapter", map[string]any{
				"manga_id": m.MangaID, "title": m.Title,
				"total_chapters": m.TotalChapters, "released_at": m.ReleasedAt,
			})
		},
	})
	if err != nil {
		push("udp", map[string]string{"state": "unavailable"})
	} else {
		defer uc.Close()
		_ = uc.Subscribe()
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "retry: 3000\n\n")
	flusher.Flush()

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			fmt.Fprint(w, ": ping\n\n")
		case m := <-out:
			data, err := json.Marshal(m.data)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", m.event, data)
		}
		flusher.Flush()
	}
}
