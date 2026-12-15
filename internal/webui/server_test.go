package webui

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mangahub/internal/udp"

	"github.com/gorilla/websocket"
)

func newGateway(t *testing.T, backendURL, tcpAddr, udpAddr string) *httptest.Server {
	t.Helper()
	g, err := New(Config{Backend: backendURL, TCPAddr: tcpAddr, UDPAddr: udpAddr})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(g.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func TestAPIProxyStaticAndSecurityHeaders(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "auth="+r.Header.Get("Authorization")+" path="+r.URL.Path)
	}))
	defer backend.Close()
	srv := newGateway(t, backend.URL, "127.0.0.1:1", "127.0.0.1:1")

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/library", nil)
	req.Header.Set("Authorization", "Bearer abc")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "auth=Bearer abc path=/api/library" {
		t.Fatalf("proxy body = %q", body)
	}

	page, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	page.Body.Close()
	if page.StatusCode != 200 || page.Header.Get("Referrer-Policy") != "no-referrer" ||
		!strings.Contains(page.Header.Get("Content-Security-Policy"), "script-src 'self'") {
		t.Fatalf("static page: %d %v", page.StatusCode, page.Header)
	}

	dead := newGateway(t, "http://127.0.0.1:1", "127.0.0.1:1", "127.0.0.1:1")
	resp, err = http.Get(dead.URL + "/api/manga")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("dead backend status = %d", resp.StatusCode)
	}
}

func TestWebSocketProxyAddsBearerHeader(t *testing.T) {
	up := websocket.Upgrader{}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok123" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			kind, data, err := c.ReadMessage()
			if err != nil {
				return
			}
			_ = c.WriteMessage(kind, append([]byte("echo:"), data...))
		}
	}))
	defer backend.Close()
	srv := newGateway(t, backend.URL, "127.0.0.1:1", "127.0.0.1:1")
	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	if _, resp, err := websocket.DefaultDialer.Dial(wsBase+"/ws", nil); err == nil || resp == nil || resp.StatusCode != 401 {
		t.Fatalf("missing token must give 401, err=%v", err)
	}
	if _, resp, err := websocket.DefaultDialer.Dial(wsBase+"/ws?token=wrong", nil); err == nil || resp == nil || resp.StatusCode != 401 {
		t.Fatalf("wrong token must give 401, err=%v", err)
	}

	c, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?token=tok123", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.WriteMessage(websocket.TextMessage, []byte("hi"))
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, data, err := c.ReadMessage(); err != nil || string(data) != "echo:hi" {
		t.Fatalf("got %q, %v", data, err)
	}

	// A page on another origin must not be able to open the socket.
	hdr := http.Header{"Origin": {"https://evil.example"}}
	if _, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws?token=tok123", hdr); err == nil {
		t.Fatal("cross-origin WebSocket was accepted")
	}
}

func TestEventsBridgeTCPAndUDP(t *testing.T) {
	// Fake TCP progress server: authenticate, then push one event.
	tcpL, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcpL.Close()
	go func() {
		conn, err := tcpL.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		in := bufio.NewScanner(conn)
		in.Scan()
		_, _ = conn.Write([]byte("{\"type\":\"authenticated\",\"user_id\":1}\n" +
			"{\"type\":\"progress_updated\",\"manga_id\":\"naruto\",\"chapter\":7,\"version\":3}\n"))
		for in.Scan() {
		}
	}()

	// Real UDP server.
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	udpServer, err := udp.NewServer(pc, func(_ context.Context, tok string) (time.Time, error) {
		return time.Now().Add(time.Hour), nil
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = udpServer.Serve() }()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = udpServer.Close(ctx)
	}()

	srv := newGateway(t, "http://127.0.0.1:1", tcpL.Addr().String(), pc.LocalAddr().String())
	if resp, err := http.Get(srv.URL + "/events"); err != nil || resp.StatusCode != 401 {
		t.Fatalf("missing token: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/events?token=abc", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type = %q", ct)
	}

	seen := make(chan string, 50)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			seen <- sc.Text()
		}
		close(seen)
	}()
	var history []string // events may arrive in any order, so remember them all
	wait := func(substr string) {
		t.Helper()
		for _, line := range history {
			if strings.Contains(line, substr) {
				return
			}
		}
		deadline := time.After(3 * time.Second)
		for {
			select {
			case line, ok := <-seen:
				if !ok {
					t.Fatalf("stream ended before %q", substr)
				}
				history = append(history, line)
				if strings.Contains(line, substr) {
					return
				}
			case <-deadline:
				t.Fatalf("did not see %q", substr)
			}
		}
	}
	wait(`"manga_id":"naruto","version":3`) // TCP progress
	wait(`"state":"subscribed"`)            // UDP subscription
	for i := 0; i < 20 && udpServer.NotifyNewChapter("one-piece", "One Piece", 1200) == 0; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	wait(`"total_chapters":1200`) // UDP chapter alert
}

func TestConceptArtworkServedLocally(t *testing.T) {
 backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
 defer backend.Close()
 srv := newGateway(t, backend.URL, "127.0.0.1:1", "127.0.0.1:1")
 for _, id := range []string{"one-piece","naruto","bleach","dragon-ball","death-note","demon-slayer","jujutsu-kaisen","my-hero-academia","haikyu","the-promised-neverland","dr-stone","assassination-classroom","chainsaw-man","spy-x-family","sakamoto-days","black-clover","one-punch-man","kaiju-no-8","kaguya-sama","golden-kamuy","mashle","hells-paradise","food-wars","yu-yu-hakusho","blue-flag","undead-unluck","attack-on-titan","fairy-tail","a-silent-voice","your-lie-in-april","fire-force","vinland-saga","blue-lock","kurokos-basketball","slam-dunk", "default"} {
  resp, err := http.Get(srv.URL + "/covers/" + id + ".svg")
  if err != nil { t.Fatal(err) }
  body, err := io.ReadAll(resp.Body); resp.Body.Close()
  if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "<svg") || !strings.Contains(resp.Header.Get("Content-Type"), "image/svg+xml") { t.Fatalf("artwork %s: HTTP %d, %v", id, resp.StatusCode, err) }
 }
 page, err := http.Get(srv.URL + "/"); if err != nil { t.Fatal(err) }
 body, err := io.ReadAll(page.Body); page.Body.Close(); if err != nil { t.Fatal(err) }
 for _, id := range []string{"login-form", "register-form", "register-confirm", "genre-filter", "status-filter"} { if !strings.Contains(string(body), "id=\""+id+"\"") { t.Fatalf("missing element %s", id) } }
}
