package http

import (
	"context"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/nexxus-io/keel/foundation/httpjson"
	"github.com/nexxus-io/keel/foundation/module"
	"net/http"
	"strings"
)

var ErrUnauthenticated = errors.New("unauthenticated")
var ErrForbidden = errors.New("forbidden")
var ErrInvalidInput = errors.New("invalid input")
var ErrNotFound = errors.New("not found")
var ErrVersionConflict = errors.New("version conflict")

type Entry struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Icon     string  `json:"icon"`
	Path     string  `json:"path"`
	Order    int     `json:"order"`
	Children []Entry `json:"children"`
}
type ManageEntry struct {
	ID           string        `json:"id"`
	Owner        string        `json:"owner"`
	Title        string        `json:"title"`
	Icon         string        `json:"icon"`
	Path         string        `json:"path"`
	Permission   string        `json:"permission"`
	Order        int           `json:"order"`
	Hidden       bool          `json:"hidden"`
	UsingDefault bool          `json:"using_default"`
	Version      int64         `json:"version"`
	Children     []ManageEntry `json:"children"`
}
type Change struct {
	Title, Icon string
	Order       int
	Hidden      bool
	Version     int64
}
type ChangeResult struct {
	Entry   ManageEntry
	Changed bool
}
type Session interface {
	List(context.Context) ([]Entry, error)
	ManageList(context.Context) ([]ManageEntry, error)
	Change(context.Context, string, Change) (ChangeResult, error)
	Reset(context.Context, string, int64) (ChangeResult, error)
}
type Authenticator interface {
	Authenticate(context.Context, string) (Session, error)
}
type Handler struct{ auth Authenticator }

func New(a Authenticator) (*Handler, error) {
	if a == nil {
		return nil, errors.New("authenticator required")
	}
	return &Handler{a}, nil
}
func (h *Handler) Register(router module.Router) error {
	router.Use(func(c *gin.Context) { c.Header("Cache-Control", "no-store"); c.Next() })
	if err := router.Handle(http.MethodGet, "", h.list); err != nil {
		return err
	}
	if err := router.Handle(http.MethodGet, "/manage", h.manageList); err != nil {
		return err
	}
	if err := router.Handle(http.MethodPut, "/manage/:id", h.change); err != nil {
		return err
	}
	return router.Handle(http.MethodPost, "/manage/:id/reset", h.reset)
}
func (h *Handler) list(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	s, ok := h.authenticate(c)
	if !ok {
		return
	}
	if c.Request.URL.RawQuery != "" {
		c.JSON(400, gin.H{"code": "invalid_query"})
		return
	}
	entries, err := s.List(c.Request.Context())
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(200, gin.H{"entries": entries})
}
func failure(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrUnauthenticated):
		c.JSON(401, gin.H{"code": "unauthenticated"})
	case errors.Is(err, ErrInvalidInput):
		c.JSON(400, gin.H{"code": "invalid_input"})
	case errors.Is(err, ErrNotFound):
		c.JSON(404, gin.H{"code": "navigation_not_found"})
	case errors.Is(err, ErrVersionConflict):
		c.JSON(409, gin.H{"code": "navigation_version_conflict"})
	case errors.Is(err, ErrForbidden):
		c.JSON(403, gin.H{"code": "forbidden"})
	default:
		c.JSON(503, gin.H{"code": "navigation_unavailable"})
	}
}

func (h *Handler) authenticate(c *gin.Context) (Session, bool) {
	headers := c.Request.Header.Values("Authorization")
	if len(headers) != 1 || !strings.HasPrefix(headers[0], "Bearer ") || len(headers[0]) <= 7 || len(headers[0]) > 8192 {
		c.JSON(401, gin.H{"code": "unauthenticated"})
		return nil, false
	}
	s, err := h.auth.Authenticate(c.Request.Context(), strings.TrimPrefix(headers[0], "Bearer "))
	if err != nil {
		failure(c, err)
		return nil, false
	}
	return s, true
}
func (h *Handler) manageList(c *gin.Context) {
	s, ok := h.authenticate(c)
	if !ok {
		return
	}
	if c.Request.URL.RawQuery != "" {
		c.JSON(400, gin.H{"code": "invalid_query"})
		return
	}
	entries, err := s.ManageList(c.Request.Context())
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(200, gin.H{"entries": entries})
}
func (h *Handler) change(c *gin.Context) {
	s, ok := h.authenticate(c)
	if !ok {
		return
	}
	headers := c.Request.Header.Values("X-Keel-Request")
	if len(headers) != 1 || headers[0] != "1" {
		c.JSON(403, gin.H{"code": "csrf_rejected"})
		return
	}
	if c.Request.URL.RawQuery != "" {
		c.JSON(400, gin.H{"code": "invalid_query"})
		return
	}
	var body struct {
		Title   *string `json:"title"`
		Icon    *string `json:"icon"`
		Order   *int    `json:"order"`
		Hidden  *bool   `json:"hidden"`
		Version *int64  `json:"version"`
	}
	err := httpjson.Decode(c.Writer, c.Request, 8192, &body)
	switch {
	case errors.Is(err, httpjson.ErrJSONRequired):
		c.JSON(415, gin.H{"code": "json_required"})
		return
	case errors.Is(err, httpjson.ErrTooLarge):
		c.JSON(413, gin.H{"code": "body_too_large"})
		return
	case err != nil:
		failure(c, ErrInvalidInput)
		return
	}
	if body.Title == nil || body.Icon == nil || body.Order == nil || body.Hidden == nil || body.Version == nil {
		failure(c, ErrInvalidInput)
		return
	}
	result, err := s.Change(c.Request.Context(), c.Param("id"), Change{Title: *body.Title, Icon: *body.Icon, Order: *body.Order, Hidden: *body.Hidden, Version: *body.Version})
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(200, gin.H{"entry": result.Entry, "changed": result.Changed})
}

func (h *Handler) reset(c *gin.Context) {
	s, ok := h.authenticate(c)
	if !ok {
		return
	}
	headers := c.Request.Header.Values("X-Keel-Request")
	if len(headers) != 1 || headers[0] != "1" {
		c.JSON(403, gin.H{"code": "csrf_rejected"})
		return
	}
	if c.Request.URL.RawQuery != "" {
		c.JSON(400, gin.H{"code": "invalid_query"})
		return
	}
	var body struct {
		Version *int64 `json:"version"`
	}
	err := httpjson.Decode(c.Writer, c.Request, 8192, &body)
	switch {
	case errors.Is(err, httpjson.ErrJSONRequired):
		c.JSON(415, gin.H{"code": "json_required"})
		return
	case errors.Is(err, httpjson.ErrTooLarge):
		c.JSON(413, gin.H{"code": "body_too_large"})
		return
	case err != nil || body.Version == nil || *body.Version < 0:
		failure(c, ErrInvalidInput)
		return
	}
	result, err := s.Reset(c.Request.Context(), c.Param("id"), *body.Version)
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(200, gin.H{"entry": result.Entry, "changed": result.Changed})
}
