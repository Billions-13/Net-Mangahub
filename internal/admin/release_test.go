package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mangahub/proto/mangapb"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeCatalog struct {
	mangapb.CatalogServiceClient
	total int32
	down  bool
}

func (f *fakeCatalog) GetManga(_ context.Context, r *mangapb.GetMangaRequest, _ ...grpc.CallOption) (*mangapb.GetMangaResponse, error) {
	if f.down {
		return nil, status.Error(codes.Unavailable, "down")
	}
	if r.GetId() != "one-piece" {
		return nil, status.Error(codes.NotFound, "missing")
	}
	return &mangapb.GetMangaResponse{Manga: &mangapb.Manga{Id: "one-piece", Title: "One Piece", TotalChapters: f.total}}, nil
}

func (f *fakeCatalog) UpdateChapters(_ context.Context, r *mangapb.UpdateChaptersRequest, _ ...grpc.CallOption) (*mangapb.UpdateChaptersResponse, error) {
	f.total = r.GetTotalChapters()
	return &mangapb.UpdateChaptersResponse{Manga: &mangapb.Manga{Id: r.GetId(), Title: "One Piece", TotalChapters: f.total}}, nil
}

type countingNotifier struct{ calls int }

func (n *countingNotifier) NotifyNewChapter(string, string, int32) int { n.calls++; return 2 }

func TestRelease(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const token = "test-admin-token-123456"
	catalog := &fakeCatalog{total: 10}
	notifier := &countingNotifier{}
	h, err := NewHandler(catalog, notifier, token, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	h.RegisterRoutes(router)

	call := func(id, tok, body string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/admin/manga/"+id+"/release", strings.NewReader(body))
		if tok != "" {
			req.Header.Set(TokenHeader, tok)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec.Code
	}

	cases := []struct {
		name, id, token, body string
		want, notifications   int
	}{
		{"no token", "one-piece", "", `{"total_chapters":11}`, 401, 0},
		{"wrong token", "one-piece", "nope", `{"total_chapters":11}`, 403, 0},
		{"bad body", "one-piece", token, `{}`, 400, 0},
		{"unknown manga", "nope", token, `{"total_chapters":11}`, 404, 0},
		{"not newer", "one-piece", token, `{"total_chapters":10}`, 409, 0},
		{"success", "one-piece", token, `{"total_chapters":11}`, 200, 1},
	}
	for _, tc := range cases {
		if got := call(tc.id, tc.token, tc.body); got != tc.want || notifier.calls != tc.notifications {
			t.Errorf("%s: status=%d notifications=%d", tc.name, got, notifier.calls)
		}
	}

	catalog.down = true
	if got := call("one-piece", token, `{"total_chapters":12}`); got != 503 || notifier.calls != 1 {
		t.Errorf("catalog down: status=%d notifications=%d", got, notifier.calls)
	}

	disabled, _ := NewHandler(catalog, notifier, "", time.Second)
	if disabled.Enabled() {
		t.Error("handler without token must be disabled")
	}
}
