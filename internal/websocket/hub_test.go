package ws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type peer struct {
	*Client
	in chan Message
}

func setup(t *testing.T) (*Hub, string) {
	t.Helper()
	hub := NewHub()
	// Authentication is covered by auth.RequireAuth; here the name is injected.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.Serve(w, r, r.URL.Query().Get("user"))
	}))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := hub.Shutdown(ctx); err != nil {
			t.Error(err)
		}
		srv.Close()
	})
	return hub, "ws" + strings.TrimPrefix(srv.URL, "http")
}

func join(t *testing.T, url, user, room string) peer {
	t.Helper()
	in := make(chan Message, 50)
	c, err := Dial(context.Background(), url+"?user="+user, "x", func(m Message) { in <- m }, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	p := peer{c, in}
	if room != "" {
		if err := c.Join(room); err != nil {
			t.Fatal(err)
		}
		expect(t, p, func(m Message) bool { return m.Type == TypeJoined && m.Room == room })
	}
	return p
}

func expect(t *testing.T, p peer, match func(Message) bool) Message {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case m := <-p.in:
			if match(m) {
				return m
			}
		case <-deadline:
			t.Fatal("expected frame not received")
		}
	}
}

func chat(text string) func(Message) bool {
	return func(m Message) bool { return m.Type == TypeMessage && m.Text == text }
}

func TestRoomIsolationAndDisconnectCleanup(t *testing.T) {
	hub, url := setup(t)
	alice := join(t, url, "alice", "room-x")
	bob := join(t, url, "bob", "room-x")
	charlie := join(t, url, "charlie", "room-y")

	_ = alice.Send("room-x", "hello x")
	if m := expect(t, bob, chat("hello x")); m.Username != "alice" {
		t.Fatalf("sender = %q", m.Username)
	}
	expect(t, alice, chat("hello x"))
	_ = charlie.Send("room-y", "hello y")
	for { // charlie must see his own message and never alice's
		m := expect(t, charlie, func(Message) bool { return true })
		if m.Text == "hello x" {
			t.Fatal("room isolation broken")
		}
		if m.Text == "hello y" {
			break
		}
	}

	bob.Close()
	expect(t, alice, func(m Message) bool { return m.Type == TypeSystem && m.Text == "bob left" })
	if hub.Count() != 2 {
		t.Fatalf("clients = %d, want 2", hub.Count())
	}
	_ = alice.Send("room-x", "still works")
	expect(t, alice, chat("still works"))
}

func TestRejectsInvalidActions(t *testing.T) {
	_, url := setup(t)
	p := join(t, url, "alice", "")
	isError := func(text string) func(Message) bool {
		return func(m Message) bool { return m.Type == TypeError && m.Error == text }
	}
	_ = p.Send("room-x", "hi")
	expect(t, p, isError("join the room before sending"))
	_ = p.Join("Bad Room!")
	expect(t, p, isError("invalid room name"))
	_ = p.Join("room-x")
	_ = p.Send("room-y", "wrong room")
	expect(t, p, isError("join the room before sending"))
	_ = p.Send("room-x", "   ")
	expect(t, p, isError("message is empty"))
	_ = p.Send("room-x", strings.Repeat("a", 501))
	expect(t, p, isError("message is too long"))
}
