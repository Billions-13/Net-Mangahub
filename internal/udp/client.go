package udp

import (
	"encoding/json"
	"errors"
	"net"
	"sync"
	"time"
)

// Client states reported through ClientHandlers.OnStatus.
const (
	StateOff         = "off"
	StateSubscribing = "subscribing"
	StateOn          = "subscribed"
	StateNoReply     = "no reply from server"
	StateRejected    = "rejected"
)

const renewEvery = 30 * time.Second

// ClientHandlers are called from the receive goroutine.
type ClientHandlers struct {
	OnStatus  func(state string)
	OnChapter func(Message)
}

// Client owns one UDP socket, so its return address stays stable.
type Client struct {
	conn     *net.UDPConn
	token    string
	handlers ClientHandlers
	renew    time.Duration

	mu     sync.Mutex
	wanted bool
	lastOK time.Time
	closed bool
	stop   chan struct{}
}

// NewClient opens the socket. Call Subscribe to start receiving alerts.
func NewClient(serverAddr, token string, handlers ClientHandlers) (*Client, error) {
	raddr, err := net.ResolveUDPAddr("udp", serverAddr)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return nil, err
	}
	c := &Client{conn: conn, token: token, handlers: handlers, renew: renewEvery, stop: make(chan struct{})}
	go c.readLoop()
	go c.renewLoop()
	return c, nil
}

// Subscribe asks for alerts and keeps renewing until Unsubscribe or Close.
func (c *Client) Subscribe() error {
	c.mu.Lock()
	c.wanted = true
	c.lastOK = time.Now()
	c.mu.Unlock()
	c.status(StateSubscribing)
	return c.send(TypeSubscribe)
}

// Unsubscribe stops renewal and tells the server to forget this address.
func (c *Client) Unsubscribe() error {
	c.mu.Lock()
	c.wanted = false
	c.mu.Unlock()
	return c.send(TypeUnsubscribe)
}

// Close unsubscribes (best-effort) and releases the socket. It never blocks
// on the handler goroutines, so it is safe to call from a UI event loop.
func (c *Client) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.wanted = false
	c.mu.Unlock()
	_ = c.send(TypeUnsubscribe)
	close(c.stop)
	_ = c.conn.Close()
}

func (c *Client) send(kind string) error {
	data, err := json.Marshal(Message{Type: kind, Token: c.token})
	if err != nil {
		return err
	}
	_, err = c.conn.Write(data)
	return err
}

func (c *Client) status(state string) {
	if c.handlers.OnStatus != nil {
		c.handlers.OnStatus(state)
	}
}

func (c *Client) isWanted() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wanted
}

func (c *Client) renewLoop() {
	ticker := time.NewTicker(c.renew)
	defer ticker.Stop()
	for {
		select {
		case <-c.stop:
			return
		case <-ticker.C:
			c.mu.Lock()
			wanted, last := c.wanted, c.lastOK
			c.mu.Unlock()
			if !wanted {
				continue
			}
			if time.Since(last) > 2*c.renew+c.renew/2 {
				c.status(StateNoReply)
			}
			_ = c.send(TypeSubscribe)
		}
	}
}

func (c *Client) readLoop() {
	buf := make([]byte, maxDatagram)
	for {
		n, err := c.conn.Read(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			// Server not listening yet; renewal will retry.
			select {
			case <-c.stop:
				return
			case <-time.After(200 * time.Millisecond):
				continue
			}
		}
		var msg Message
		if json.Unmarshal(buf[:n], &msg) != nil {
			continue
		}
		switch msg.Type {
		case TypeSubscribed:
			if !c.isWanted() {
				continue
			}
			c.mu.Lock()
			c.lastOK = time.Now()
			c.mu.Unlock()
			c.status(StateOn)
		case TypeUnsubscribed:
			if !c.isWanted() {
				c.status(StateOff)
			}
		case TypeError:
			c.status(StateRejected + ": " + msg.Error)
		case TypeNewChapter:
			if c.isWanted() && c.handlers.OnChapter != nil {
				c.handlers.OnChapter(msg)
			}
		}
	}
}
