package tui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAPIErrorsAndAuthHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"Bearer token required"}`))
			return
		}
		_, _ = w.Write([]byte(`{"library":[{"manga_id":"naruto","status":"reading","current_chapter":3,"version":2}]}`))
	}))
	defer srv.Close()

	api := NewAPI(srv.URL)
	_, err := api.Library(context.Background())
	if !IsUnauthorized(err) || err.Error() != "Bearer token required (HTTP 401)" {
		t.Fatalf("error = %v", err)
	}
	entries, err := api.WithToken("tok").Library(context.Background())
	if err != nil || len(entries) != 1 || entries[0].CurrentChapter != 3 {
		t.Fatalf("entries = %+v, err = %v", entries, err)
	}
}
