package client

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeServer runs script once per accepted connection.
func fakeServer(t *testing.T, script func(n int, conn net.Conn, in *bufio.Scanner)) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for n := 1; ; n++ {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func(n int) {
				defer conn.Close()
				script(n, conn, bufio.NewScanner(conn))
			}(n)
		}
	}()
	return l.Addr().String()
}

func run(t *testing.T, addr string) (chan string, chan Event, chan struct{}) {
	t.Helper()
	states, events, done := make(chan string, 100), make(chan Event, 10), make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		defer close(done)
		Run(ctx, addr, "tok", Handlers{
			OnState:    func(s string) { states <- s },
			OnProgress: func(e Event) { events <- e },
		}, Options{MinBackoff: 10 * time.Millisecond, MaxBackoff: 20 * time.Millisecond})
	}()
	return states, events, done
}

func nextEvent(t *testing.T, events chan Event) Event {
	t.Helper()
	select {
	case e := <-events:
		return e
	case <-time.After(2 * time.Second):
		t.Fatal("no event")
		return Event{}
	}
}

func TestSplitAndCoalescedFramesThenReconnect(t *testing.T) {
	addr := fakeServer(t, func(n int, conn net.Conn, in *bufio.Scanner) {
		if !in.Scan() || !strings.Contains(in.Text(), `"type":"auth"`) {
			return
		}
		if n == 1 {
			// One frame split across writes, then two frames in one write.
			_, _ = conn.Write([]byte("{\"type\":\"authenticated\",\"user_id\":1}\n{\"type\":\"progress_"))
			time.Sleep(20 * time.Millisecond)
			_, _ = conn.Write([]byte("updated\",\"manga_id\":\"a\",\"chapter\":1,\"version\":2}\n" +
				"{\"type\":\"progress_updated\",\"manga_id\":\"b\",\"chapter\":3,\"version\":4}\n"))
			time.Sleep(20 * time.Millisecond)
			return // drop the connection
		}
		_, _ = conn.Write([]byte("{\"type\":\"authenticated\",\"user_id\":1}\n" +
			"{\"type\":\"progress_updated\",\"manga_id\":\"c\",\"chapter\":0,\"version\":5}\n"))
		in.Scan()
	})
	_, events, _ := run(t, addr)
	for _, want := range []Event{{"a", 1, 2}, {"b", 3, 4}, {"c", 0, 5}} {
		if got := nextEvent(t, events); got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
}

func TestAuthFailureStopsRetrying(t *testing.T) {
	addr := fakeServer(t, func(_ int, conn net.Conn, in *bufio.Scanner) {
		in.Scan()
		_, _ = conn.Write([]byte("{\"type\":\"error\",\"error\":\"invalid or expired token\"}\n"))
	})
	states, _, done := run(t, addr)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop")
	}
	last := ""
	for len(states) > 0 {
		last = <-states
	}
	if last != StateAuthFailed {
		t.Fatalf("state = %q", last)
	}
}
