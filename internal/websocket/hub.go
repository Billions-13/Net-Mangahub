package ws

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"mangahub/internal/auth"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const (
	pongWait    = 60 * time.Second
	pingPeriod  = 25 * time.Second
	writeWait   = 5 * time.Second
	sendBacklog = 32
)

type client struct {
	conn     *websocket.Conn
	username string
	room     string // guarded by Hub.mu
	send     chan Message
	done     chan struct{}
	once     sync.Once
}

func (c *client) close() {
	c.once.Do(func() {
		close(c.done)
		_ = c.conn.Close()
	})
}

// enqueue never blocks: a client that cannot keep up is disconnected.
func (c *client) enqueue(m Message) {
	select {
	case <-c.done:
	case c.send <- m:
	default:
		c.close()
	}
}

// Hub tracks connected clients and their room membership.
type Hub struct {
	upgrader websocket.Upgrader // default CheckOrigin rejects cross-site browsers

	mu      sync.Mutex
	clients map[*client]struct{}
	closed  bool
	wg      sync.WaitGroup
}

// NewHub returns an empty hub.
func NewHub() *Hub {
	return &Hub{clients: make(map[*client]struct{})}
}

// Handler must be mounted after auth.Handler.RequireAuth().
func (h *Hub) Handler(db *sql.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, ok := auth.CurrentUserID(c)
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
			return
		}
		var username string
		if err := db.QueryRowContext(c.Request.Context(),
			"SELECT username FROM users WHERE id = ?", userID).Scan(&username); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "user lookup failed"})
			return
		}
		h.Serve(c.Writer, c.Request, username)
	}
}

// Serve upgrades an already authenticated request and blocks until it ends.
func (h *Hub) Serve(w http.ResponseWriter, r *http.Request, username string) {
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return // Upgrade already wrote the HTTP error.
	}
	cl := &client{conn: conn, username: username, send: make(chan Message, sendBacklog), done: make(chan struct{})}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		cl.close()
		return
	}
	h.clients[cl] = struct{}{}
	h.wg.Add(1)
	h.mu.Unlock()
	defer h.wg.Done()

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		writeLoop(cl)
	}()
	h.readLoop(cl)
	h.remove(cl)
	<-writerDone
}

func (h *Hub) readLoop(cl *client) {
	cl.conn.SetReadLimit(maxFrameBytes)
	_ = cl.conn.SetReadDeadline(time.Now().Add(pongWait))
	cl.conn.SetPongHandler(func(string) error {
		return cl.conn.SetReadDeadline(time.Now().Add(pongWait))
	})
	for {
		_, data, err := cl.conn.ReadMessage()
		if err != nil {
			return
		}
		var msg Message
		if err := json.Unmarshal(data, &msg); err != nil {
			cl.enqueue(Message{Type: TypeError, Error: "invalid JSON"})
			continue
		}
		switch msg.Type {
		case TypeJoin:
			h.join(cl, msg.Room)
		case TypeMessage:
			h.publish(cl, msg.Room, msg.Text)
		default:
			cl.enqueue(Message{Type: TypeError, Error: "unsupported message type"})
		}
	}
}

func writeLoop(cl *client) {
	ticker := time.NewTicker(pingPeriod)
	defer ticker.Stop()
	defer cl.close()
	for {
		select {
		case <-cl.done:
			return
		case m := <-cl.send:
			_ = cl.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := cl.conn.WriteJSON(m); err != nil {
				return
			}
		case <-ticker.C:
			if err := cl.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeWait)); err != nil {
				return
			}
		}
	}
}

// join moves a client into one room; a client is in at most one room.
func (h *Hub) join(cl *client, room string) {
	if !ValidRoom(room) {
		cl.enqueue(Message{Type: TypeError, Error: "invalid room name"})
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if cl.room == room {
		cl.enqueue(Message{Type: TypeJoined, Room: room})
		return
	}
	previous := cl.room
	cl.room = room
	if previous != "" {
		h.broadcastLocked(previous, system(previous, cl.username+" left"))
	}
	cl.enqueue(Message{Type: TypeJoined, Room: room})
	h.broadcastLocked(room, system(room, cl.username+" joined"))
}

func (h *Hub) publish(cl *client, room, text string) {
	text = clean(text)
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case cl.room == "" || cl.room != room:
		cl.enqueue(Message{Type: TypeError, Error: "join the room before sending"})
	case text == "":
		cl.enqueue(Message{Type: TypeError, Error: "message is empty"})
	case utf8.RuneCountInString(text) > maxTextRunes:
		cl.enqueue(Message{Type: TypeError, Error: "message is too long"})
	default:
		h.broadcastLocked(room, Message{
			Type: TypeMessage, Room: room, Username: cl.username, Text: text,
			SentAt: time.Now().UTC().Format(time.RFC3339),
		})
	}
}

// clean drops control characters, which could corrupt a terminal.
func clean(text string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text))
}

func system(room, text string) Message {
	return Message{Type: TypeSystem, Room: room, Text: text, SentAt: time.Now().UTC().Format(time.RFC3339)}
}

func (h *Hub) broadcastLocked(room string, m Message) {
	for cl := range h.clients {
		if cl.room == room {
			cl.enqueue(m)
		}
	}
}

func (h *Hub) remove(cl *client) {
	cl.close()
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[cl]; !ok {
		return
	}
	delete(h.clients, cl)
	if cl.room != "" {
		h.broadcastLocked(cl.room, system(cl.room, cl.username+" left"))
	}
}

// Count returns the number of connected clients.
func (h *Hub) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

// Shutdown closes all connections. http.Server.Shutdown does not do this for
// upgraded connections.
func (h *Hub) Shutdown(ctx context.Context) error {
	h.mu.Lock()
	h.closed = true
	for cl := range h.clients {
		cl.close()
	}
	h.mu.Unlock()

	finished := make(chan struct{})
	go func() {
		h.wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
