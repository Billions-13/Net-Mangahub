package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Manga mirrors the REST manga object.
type Manga struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Author        string   `json:"author"`
	Genres        []string `json:"genres"`
	Status        string   `json:"status"`
	TotalChapters int32    `json:"total_chapters"`
	Description   string   `json:"description"`
}

// Entry mirrors one library row.
type Entry struct {
	MangaID        string `json:"manga_id"`
	Status         string `json:"status"`
	CurrentChapter int32  `json:"current_chapter"`
	Version        int64  `json:"version"`
	UpdatedAt      string `json:"updated_at"`
}

// APIError is a non-2xx response.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("%s (HTTP %d)", e.Message, e.Status) }

// IsUnauthorized reports an expired or invalid session.
func IsUnauthorized(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized
}

// API is the REST client. The TUI never opens a database.
// A value is immutable; WithToken returns a copy, so goroutines can share it.
type API struct {
	base  string
	token string
	http  *http.Client
}

// NewAPI takes a base URL such as http://127.0.0.1:8080.
func NewAPI(base string) *API {
	return &API{base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: 8 * time.Second}}
}

// WithToken returns a client that authenticates as the logged-in user.
func (a *API) WithToken(token string) *API {
	clone := *a
	clone.token = token
	return &clone
}

func (a *API) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach the server: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &e) != nil || e.Error == "" {
			e.Error = http.StatusText(resp.StatusCode)
		}
		return &APIError{Status: resp.StatusCode, Message: e.Error}
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("invalid server response: %w", err)
		}
	}
	return nil
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// Register creates an account; it does not log in.
func (a *API) Register(ctx context.Context, user, pass string) error {
	return a.do(ctx, http.MethodPost, "/api/auth/register", credentials{user, pass}, nil)
}

// Login returns the access token.
func (a *API) Login(ctx context.Context, user, pass string) (string, error) {
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := a.do(ctx, http.MethodPost, "/api/auth/login", credentials{user, pass}, &out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", errors.New("server returned no token")
	}
	return out.AccessToken, nil
}

// Search lists manga; an empty query lists all.
func (a *API) Search(ctx context.Context, q string) ([]Manga, error) {
	var out struct {
		Manga []Manga `json:"manga"`
	}
	err := a.do(ctx, http.MethodGet, "/api/manga?q="+url.QueryEscape(q), nil, &out)
	return out.Manga, err
}

// Manga fetches one title.
func (a *API) Manga(ctx context.Context, id string) (Manga, error) {
	var out struct {
		Manga Manga `json:"manga"`
	}
	err := a.do(ctx, http.MethodGet, "/api/manga/"+url.PathEscape(id), nil, &out)
	return out.Manga, err
}

// Library returns the user's entries.
func (a *API) Library(ctx context.Context) ([]Entry, error) {
	var out struct {
		Library []Entry `json:"library"`
	}
	err := a.do(ctx, http.MethodGet, "/api/library", nil, &out)
	return out.Library, err
}

// Add puts a manga into the library.
func (a *API) Add(ctx context.Context, mangaID, status string) error {
	return a.do(ctx, http.MethodPost, "/api/library",
		map[string]string{"manga_id": mangaID, "status": status}, nil)
}

// Update changes progress; version guards against overwriting newer data.
func (a *API) Update(ctx context.Context, mangaID string, chapter int32, status string, version int64) (Entry, error) {
	var out struct {
		Entry Entry `json:"entry"`
	}
	err := a.do(ctx, http.MethodPut, "/api/library/"+url.PathEscape(mangaID)+"/progress",
		map[string]any{"current_chapter": chapter, "status": status, "version": version}, &out)
	return out.Entry, err
}
