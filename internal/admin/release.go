// Package admin exposes the protected chapter-release trigger.
package admin

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"mangahub/proto/mangapb"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TokenHeader carries the admin secret (ADMIN_TOKEN in .env).
const TokenHeader = "X-Admin-Token"

const minTokenLength = 16

// Notifier is implemented by udp.Server.
type Notifier interface {
	NotifyNewChapter(mangaID, title string, totalChapters int32) int
}

// Handler serves POST /api/admin/manga/:id/release.
type Handler struct {
	catalog  mangapb.CatalogServiceClient
	notifier Notifier
	token    string
	timeout  time.Duration
	mu       sync.Mutex // keeps the "is it new?" check and the update together
}

// NewHandler accepts an empty token; the route then answers 503 (disabled).
func NewHandler(catalog mangapb.CatalogServiceClient, notifier Notifier, token string, timeout time.Duration) (*Handler, error) {
	if catalog == nil || timeout <= 0 {
		return nil, errors.New("admin: catalog client and positive timeout are required")
	}
	token = strings.TrimSpace(token)
	if len(token) < minTokenLength || strings.HasPrefix(token, "CHANGE_ME") {
		token = ""
	}
	return &Handler{catalog: catalog, notifier: notifier, token: token, timeout: timeout}, nil
}

// Enabled reports whether a usable admin token was configured.
func (h *Handler) Enabled() bool { return h.token != "" }

// RegisterRoutes mounts the release endpoint.
func (h *Handler) RegisterRoutes(router gin.IRouter) {
	router.POST("/api/admin/manga/:id/release", h.Release)
}

func fail(c *gin.Context, code int, message string) {
	c.JSON(code, gin.H{"error": message})
}

// Release raises total_chapters through gRPC and, only on success, notifies.
func (h *Handler) Release(c *gin.Context) {
	if h.token == "" {
		fail(c, http.StatusServiceUnavailable, "admin release is disabled: set ADMIN_TOKEN")
		return
	}
	given := c.GetHeader(TokenHeader)
	if given == "" {
		fail(c, http.StatusUnauthorized, "admin token required")
		return
	}
	if subtle.ConstantTimeCompare([]byte(given), []byte(h.token)) != 1 {
		fail(c, http.StatusForbidden, "invalid admin token")
		return
	}

	var body struct {
		TotalChapters *int32 `json:"total_chapters"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<10)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || body.TotalChapters == nil || *body.TotalChapters <= 0 {
		fail(c, http.StatusBadRequest, "body must be {\"total_chapters\": <positive integer>}")
		return
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		fail(c, http.StatusBadRequest, "body must contain one JSON object")
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	ctx, cancel := context.WithTimeout(c.Request.Context(), h.timeout)
	defer cancel()

	id := c.Param("id")
	current, err := h.catalog.GetManga(ctx, &mangapb.GetMangaRequest{Id: id})
	if err != nil {
		grpcFail(c, err)
		return
	}
	if *body.TotalChapters <= current.GetManga().GetTotalChapters() {
		fail(c, http.StatusConflict, "total_chapters must be greater than the current value")
		return
	}
	updated, err := h.catalog.UpdateChapters(ctx, &mangapb.UpdateChaptersRequest{Id: id, TotalChapters: *body.TotalChapters})
	if err != nil {
		grpcFail(c, err)
		return
	}
	m := updated.GetManga()
	notified := 0
	if h.notifier != nil {
		notified = h.notifier.NotifyNewChapter(m.GetId(), m.GetTitle(), m.GetTotalChapters())
	}
	c.JSON(http.StatusOK, gin.H{
		"manga":    gin.H{"id": m.GetId(), "title": m.GetTitle(), "total_chapters": m.GetTotalChapters()},
		"notified": notified,
	})
}

func grpcFail(c *gin.Context, err error) {
	switch status.Code(err) {
	case codes.InvalidArgument:
		fail(c, http.StatusBadRequest, "invalid release request")
	case codes.NotFound:
		fail(c, http.StatusNotFound, "manga not found")
	case codes.FailedPrecondition:
		fail(c, http.StatusConflict, "total chapters cannot decrease")
	default:
		fail(c, http.StatusServiceUnavailable, "catalog service unavailable")
	}
}
