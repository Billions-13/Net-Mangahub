package udp

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"time"
)

const (
	// DefaultSubscriberTTL removes receivers that stopped renewing.
	DefaultSubscriberTTL = 90 * time.Second
	maxSubscribers       = 256
)

type subscriber struct {
	addr    net.Addr
	expires time.Time
}

// Server keeps the set of subscribed return addresses.
type Server struct {
	conn     net.PacketConn
	validate Validator
	ttl      time.Duration

	mu   sync.Mutex
	subs map[string]subscriber
	done chan struct{}
	once sync.Once
}

// NewServer wraps an already bound packet connection.
func NewServer(conn net.PacketConn, validate Validator, ttl time.Duration) (*Server, error) {
	if conn == nil || validate == nil {
		return nil, errors.New("udp: connection and validator are required")
	}
	if ttl <= 0 {
		ttl = DefaultSubscriberTTL
	}
	return &Server{
		conn:     conn,
		validate: validate,
		ttl:      ttl,
		subs:     make(map[string]subscriber),
		done:     make(chan struct{}),
	}, nil
}

// Serve reads datagrams until Close is called.
func (s *Server) Serve() error {
	defer close(s.done)
	buf := make([]byte, maxDatagram+1)
	for {
		n, addr, err := s.conn.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			// A vanished receiver can surface as a read error (notably on
			// Windows). It must not stop the service.
			time.Sleep(20 * time.Millisecond)
			continue
		}
		if n > maxDatagram {
			s.send(addr, Message{Type: TypeError, Error: "datagram too large"})
			continue
		}
		s.handle(buf[:n], addr)
	}
}

func (s *Server) handle(data []byte, addr net.Addr) {
	var msg Message
	if err := json.Unmarshal(data, &msg); err != nil {
		s.send(addr, Message{Type: TypeError, Error: "invalid JSON"})
		return
	}
	if msg.Type != TypeSubscribe && msg.Type != TypeUnsubscribe {
		s.send(addr, Message{Type: TypeError, Error: "unsupported message type"})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	tokenExpiry, err := s.validate(ctx, msg.Token)
	if err != nil {
		s.send(addr, Message{Type: TypeError, Error: "invalid or expired token"})
		return
	}

	key := addr.String()
	if msg.Type == TypeUnsubscribe {
		s.mu.Lock()
		delete(s.subs, key)
		s.mu.Unlock()
		s.send(addr, Message{Type: TypeUnsubscribed})
		return
	}

	expires := time.Now().Add(s.ttl)
	if tokenExpiry.Before(expires) {
		expires = tokenExpiry
	}
	s.mu.Lock()
	s.prune(time.Now())
	if _, known := s.subs[key]; !known && len(s.subs) >= maxSubscribers {
		s.mu.Unlock()
		s.send(addr, Message{Type: TypeError, Error: "subscriber limit reached"})
		return
	}
	s.subs[key] = subscriber{addr: addr, expires: expires}
	s.mu.Unlock()
	s.send(addr, Message{Type: TypeSubscribed})
}

// prune must be called with s.mu held.
func (s *Server) prune(now time.Time) {
	for key, sub := range s.subs {
		if !sub.expires.After(now) {
			delete(s.subs, key)
		}
	}
}

// NotifyNewChapter sends one datagram to every live subscriber and returns
// the number of datagrams handed to the network (not a delivery guarantee).
func (s *Server) NotifyNewChapter(mangaID, title string, total int32) int {
	s.mu.Lock()
	s.prune(time.Now())
	targets := make([]net.Addr, 0, len(s.subs))
	for _, sub := range s.subs {
		targets = append(targets, sub.addr)
	}
	s.mu.Unlock()

	msg := Message{
		Type:          TypeNewChapter,
		MangaID:       mangaID,
		Title:         title,
		TotalChapters: total,
		ReleasedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	sent := 0
	for _, addr := range targets {
		if s.send(addr, msg) == nil {
			sent++
		}
	}
	return sent
}

func (s *Server) send(addr net.Addr, msg Message) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	_, err = s.conn.WriteTo(data, addr)
	return err
}

// Close stops Serve and waits for it, bounded by ctx. Call after Serve started.
func (s *Server) Close(ctx context.Context) error {
	s.once.Do(func() { _ = s.conn.Close() })
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
