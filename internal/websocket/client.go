package ws

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Client is the TUI side of the chat protocol.
type Client struct {
	conn    *websocket.Conn
	writeMu sync.Mutex

	mu     sync.Mutex
	closed bool
}

// Dial connects with the login JWT. onMessage runs on the receive goroutine;
// onClose runs once if the connection drops without Close being called.
func Dial(ctx context.Context, url, token string, onMessage func(Message), onClose func(error)) (*Client, error) {
	header := http.Header{"Authorization": {"Bearer " + token}}
	conn, resp, err := websocket.DefaultDialer.DialContext(ctx, url, header)
	if err != nil {
		if resp != nil {
			return nil, fmt.Errorf("websocket: server answered %s", resp.Status)
		}
		return nil, fmt.Errorf("websocket: %w", err)
	}
	c := &Client{conn: conn}

	// The server pings regularly; silence means the connection is dead.
	alive := func() { _ = conn.SetReadDeadline(time.Now().Add(pongWait)) }
	alive()
	defaultPing := conn.PingHandler()
	conn.SetPingHandler(func(data string) error {
		alive()
		return defaultPing(data)
	})

	go func() {
		for {
			var m Message
			if err := conn.ReadJSON(&m); err != nil {
				c.mu.Lock()
				expected := c.closed
				c.mu.Unlock()
				_ = conn.Close()
				if !expected && onClose != nil {
					onClose(err)
				}
				return
			}
			alive()
			if onMessage != nil {
				onMessage(m)
			}
		}
	}()
	return c, nil
}

func (c *Client) write(m Message) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
	return c.conn.WriteJSON(m)
}

// Join switches to a room.
func (c *Client) Join(room string) error { return c.write(Message{Type: TypeJoin, Room: room}) }

// Send posts text to the joined room.
func (c *Client) Send(room, text string) error {
	return c.write(Message{Type: TypeMessage, Room: room, Text: text})
}

// Close ends the connection without waiting for the receive goroutine.
func (c *Client) Close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	_ = c.conn.Close()
}
