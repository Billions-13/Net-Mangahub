package udp

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func testValidator(_ context.Context, token string) (time.Time, error) {
	if token != "good" {
		return time.Time{}, errors.New("bad token")
	}
	return time.Now().Add(time.Hour), nil
}

func startServer(t *testing.T, ttl time.Duration) (*Server, string) {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(conn, testValidator, ttl)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = s.Serve() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := s.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	return s, conn.LocalAddr().String()
}

type testClient struct {
	*Client
	states   chan string
	chapters chan Message
}

func newTestClient(t *testing.T, addr, token string) testClient {
	t.Helper()
	states := make(chan string, 20)
	chapters := make(chan Message, 20)
	c, err := NewClient(addr, token, ClientHandlers{
		OnStatus:  func(s string) { states <- s },
		OnChapter: func(m Message) { chapters <- m },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return testClient{c, states, chapters}
}

func waitState(t *testing.T, c testClient, want string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case got := <-c.states:
			if got == want {
				return
			}
		case <-deadline:
			t.Fatalf("state %q not reached", want)
		}
	}
}

func TestOnlySubscribedClientsReceive(t *testing.T) {
	s, addr := startServer(t, time.Minute)
	a, b, c := newTestClient(t, addr, "good"), newTestClient(t, addr, "good"), newTestClient(t, addr, "good")
	for _, cl := range []testClient{a, b, c} {
		if err := cl.Subscribe(); err != nil {
			t.Fatal(err)
		}
		waitState(t, cl, StateOn)
	}
	if err := c.Unsubscribe(); err != nil {
		t.Fatal(err)
	}
	waitState(t, c, StateOff)

	if n := s.NotifyNewChapter("one-piece", "One Piece", 1200); n != 2 {
		t.Fatalf("sent=%d, want 2", n)
	}
	for _, cl := range []testClient{a, b} {
		select {
		case m := <-cl.chapters:
			if m.MangaID != "one-piece" || m.TotalChapters != 1200 {
				t.Fatalf("unexpected message %+v", m)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("subscriber received nothing")
		}
	}
	select {
	case <-c.chapters:
		t.Fatal("unsubscribed client received an alert")
	case <-time.After(200 * time.Millisecond):
	}
}

func TestBadTokenRejected(t *testing.T) {
	s, addr := startServer(t, time.Minute)
	c := newTestClient(t, addr, "bad")
	_ = c.Subscribe()
	waitState(t, c, StateRejected+": invalid or expired token")
	if n := s.NotifyNewChapter("x", "X", 1); n != 0 {
		t.Fatalf("sent=%d, want 0", n)
	}
}

func TestSilentReceiverExpiresAndServerSurvives(t *testing.T) {
	s, addr := startServer(t, 100*time.Millisecond)

	// A receiver that subscribes and disappears without unsubscribing.
	raw, err := net.Dial("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = raw.Write([]byte(`{"type":"subscribe","token":"good"}`))
	_ = raw.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := raw.Read(make([]byte, 512)); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
	s.NotifyNewChapter("x", "X", 1)
	time.Sleep(150 * time.Millisecond)
	if n := s.NotifyNewChapter("x", "X", 2); n != 0 {
		t.Fatalf("expired subscriber still targeted: %d", n)
	}

	c := newTestClient(t, addr, "good")
	_ = c.Subscribe()
	waitState(t, c, StateOn)
}

func TestMalformedDatagram(t *testing.T) {
	_, addr := startServer(t, time.Minute)
	raw, err := net.Dial("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	_, _ = raw.Write([]byte("not json"))
	_ = raw.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 512)
	n, err := raw.Read(buf)
	if err != nil || string(buf[:n]) != `{"type":"error","error":"invalid JSON"}` {
		t.Fatalf("got %q, %v", buf[:n], err)
	}
}
