// Package client is the TUI side of the TCP progress protocol
// (docs/TCP_PROGRESS_CONTRACT.md).
package client

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"time"
)

// Connection states reported through Handlers.OnState.
const (
	StateConnecting   = "connecting"
	StateConnected    = "connected"
	StateDisconnected = "disconnected, retrying"
	StateAuthFailed   = "authentication failed"
)

const maxLine = 64 * 1024

var errAuth = errors.New("tcp: authentication rejected")

// Event is a progress_updated frame.
type Event struct {
	MangaID string
	Chapter int32
	Version int64
}

// Handlers are called from the connection goroutine.
type Handlers struct {
	OnState    func(state string)
	OnProgress func(Event)
}

// Options tunes timing; zero values select the defaults.
type Options struct {
	PingEvery   time.Duration // default 20s
	ReadTimeout time.Duration // default 50s
	MinBackoff  time.Duration // default 1s
	MaxBackoff  time.Duration // default 10s
}

func (o *Options) defaults() {
	if o.PingEvery <= 0 {
		o.PingEvery = 20 * time.Second
	}
	if o.ReadTimeout <= 0 {
		o.ReadTimeout = 50 * time.Second
	}
	if o.MinBackoff <= 0 {
		o.MinBackoff = time.Second
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = 10 * time.Second
	}
}

type frame struct {
	Type    string `json:"type"`
	Token   string `json:"token,omitempty"`
	Error   string `json:"error,omitempty"`
	MangaID string `json:"manga_id,omitempty"`
	Chapter int32  `json:"chapter,omitempty"`
	Version int64  `json:"version,omitempty"`
}

// Run connects, authenticates and reads events, reconnecting until ctx is
// cancelled or the server rejects the token. It blocks; start it in a goroutine.
// After every StateConnected the caller should reload the library over HTTP,
// because the server does not store events for offline clients.
func Run(ctx context.Context, addr, token string, h Handlers, o Options) {
	o.defaults()
	state := func(s string) {
		if h.OnState != nil && ctx.Err() == nil {
			h.OnState(s)
		}
	}
	backoff := o.MinBackoff
	for ctx.Err() == nil {
		state(StateConnecting)
		authenticated, err := session(ctx, addr, token, h, o, state)
		if errors.Is(err, errAuth) {
			state(StateAuthFailed)
			return
		}
		state(StateDisconnected)
		if authenticated {
			backoff = o.MinBackoff
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, o.MaxBackoff)
	}
}

func session(ctx context.Context, addr, token string, h Handlers, o Options, state func(string)) (bool, error) {
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false, err
	}
	done := make(chan struct{})
	defer close(done)
	defer conn.Close()
	go func() { // unblock Read when the caller cancels
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()

	write := func(f frame) error {
		data, err := json.Marshal(f)
		if err != nil {
			return err
		}
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, err = conn.Write(append(data, '\n'))
		return err
	}
	if err := write(frame{Type: "auth", Token: token}); err != nil {
		return false, err
	}

	// TCP is a byte stream: the scanner splits it into newline-ended frames.
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), maxLine)
	authenticated := false
	for {
		_ = conn.SetReadDeadline(time.Now().Add(o.ReadTimeout))
		if !scanner.Scan() {
			if err := scanner.Err(); err != nil {
				return authenticated, err
			}
			return authenticated, errors.New("tcp: connection closed")
		}
		var f frame
		if err := json.Unmarshal(scanner.Bytes(), &f); err != nil {
			return authenticated, err
		}
		switch f.Type {
		case "authenticated":
			if authenticated {
				continue
			}
			authenticated = true
			state(StateConnected)
			go func() { // the only writer after authentication
				ticker := time.NewTicker(o.PingEvery)
				defer ticker.Stop()
				for {
					select {
					case <-done:
						return
					case <-ticker.C:
						if write(frame{Type: "ping"}) != nil {
							_ = conn.Close()
							return
						}
					}
				}
			}()
		case "progress_updated":
			if authenticated && h.OnProgress != nil && ctx.Err() == nil {
				h.OnProgress(Event{MangaID: f.MangaID, Chapter: f.Chapter, Version: f.Version})
			}
		case "error":
			if !authenticated && (f.Error == "invalid or expired token" || f.Error == "authentication required") {
				return false, errAuth
			}
			return authenticated, errors.New("tcp: " + f.Error)
		}
	}
}
