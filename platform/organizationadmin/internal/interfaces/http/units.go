// Package http adapts organization administration to HTTP.
package http

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nexxus-io/keel/foundation/httpjson"
	"github.com/nexxus-io/keel/foundation/module"
)

var (
	ErrUnauthenticated         = errors.New("unauthenticated")
	ErrForbidden               = errors.New("forbidden")
	ErrInvalidInput            = errors.New("invalid input")
	ErrInvalidQuery            = errors.New("invalid query")
	ErrDuplicate               = errors.New("organization name taken")
	ErrQueryTooBroad           = errors.New("query too broad")
	ErrMembershipVersion       = errors.New("membership version conflict")
	ErrUnitVersion             = errors.New("organization version conflict")
	ErrInvalidMove             = errors.New("invalid organization move")
	ErrInactivePermissionScope = errors.New("inactive permission scope conflict")
	ErrInactiveScopeScanLimit  = errors.New("inactive scope scan limit")
)

type Unit struct {
	ID             string `json:"id"`
	ParentID       string `json:"parent_id"`
	Name           string `json:"name"`
	Kind           string `json:"kind"`
	Description    string `json:"description"`
	Version        int64  `json:"version"`
	ParentHidden   bool   `json:"parent_hidden"`
	CanCreateChild bool   `json:"can_create_child"`
	CanUpdate      bool   `json:"can_update"`
	CanMove        bool   `json:"can_move"`
}
type Input struct{ ParentID, Name, Kind, Description string }
type UpdateInput struct {
	Name, Kind, Description string
	ParentID                *string
	Version                 int64
}
type UpdateResult struct {
	ID      string `json:"id"`
	Version int64  `json:"version"`
}
type Query struct {
	Search, After string
	Limit         int
}
type Page struct {
	Units     []Unit `json:"units"`
	NextAfter string `json:"next_after"`
}
type Authenticator interface {
	Authenticate(context.Context, string) (Session, error)
}
type Session interface {
	Create(context.Context, Input) (Unit, error)
	List(context.Context, Query) (Page, error)
	Update(context.Context, string, UpdateInput) (UpdateResult, error)
	GetMemberships(context.Context, string) (MembershipSet, error)
	ReplaceMemberships(context.Context, string, int64, MembershipSelection) (MembershipSet, error)
}
type Handler struct{ auth Authenticator }

func New(auth Authenticator) (*Handler, error) {
	if auth == nil {
		return nil, errors.New("authenticator required")
	}
	return &Handler{auth: auth}, nil
}
func (h *Handler) Register(router module.Router) error {
	router.Use(func(c *gin.Context) { c.Header("Cache-Control", "no-store"); c.Next() })
	if err := router.Handle(http.MethodGet, "", h.list); err != nil {
		return err
	}
	if err := router.Handle(http.MethodPost, "", h.create); err != nil {
		return err
	}
	if err := router.Handle(http.MethodGet, "/members/:id", h.getMemberships); err != nil {
		return err
	}
	if err := router.Handle(http.MethodPut, "/members/:id", h.replaceMemberships); err != nil {
		return err
	}
	return router.Handle(http.MethodPatch, "/:id", h.update)
}
func (h *Handler) authenticate(c *gin.Context) (Session, bool) {
	headers := c.Request.Header.Values("Authorization")
	if len(headers) != 1 || !strings.HasPrefix(headers[0], "Bearer ") || len(headers[0]) <= len("Bearer ") || len(headers[0]) > 8192 {
		failure(c, ErrUnauthenticated)
		return nil, false
	}
	s, err := h.auth.Authenticate(c.Request.Context(), strings.TrimPrefix(headers[0], "Bearer "))
	if err != nil {
		failure(c, err)
		return nil, false
	}
	return s, true
}
func (h *Handler) list(c *gin.Context) {
	s, ok := h.authenticate(c)
	if !ok {
		return
	}
	values, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		failure(c, ErrInvalidQuery)
		return
	}
	for name, v := range values {
		if (name != "search" && name != "after" && name != "limit") || len(v) != 1 {
			failure(c, ErrInvalidQuery)
			return
		}
	}
	limit := 20
	if v, ok := values["limit"]; ok {
		n, err := strconv.Atoi(v[0])
		if err != nil || n < 1 || n > 100 {
			failure(c, ErrInvalidQuery)
			return
		}
		limit = n
	}
	page, err := s.List(c.Request.Context(), Query{Search: values.Get("search"), After: values.Get("after"), Limit: limit})
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}
func (h *Handler) create(c *gin.Context) {
	s, ok := h.authenticate(c)
	if !ok {
		return
	}
	headers := c.Request.Header.Values("X-Keel-Request")
	if len(headers) != 1 || headers[0] != "1" {
		c.JSON(http.StatusForbidden, gin.H{"code": "csrf_rejected"})
		return
	}
	if c.Request.URL.RawQuery != "" {
		failure(c, ErrInvalidQuery)
		return
	}
	var body struct {
		ParentID    *string `json:"parent_id"`
		Name        *string `json:"name"`
		Kind        *string `json:"kind"`
		Description *string `json:"description"`
	}
	err := httpjson.Decode(c.Writer, c.Request, 8192, &body)
	switch {
	case errors.Is(err, httpjson.ErrJSONRequired):
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"code": "json_required"})
		return
	case errors.Is(err, httpjson.ErrTooLarge):
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"code": "body_too_large"})
		return
	case err != nil:
		failure(c, ErrInvalidInput)
		return
	}
	if body.ParentID == nil || body.Name == nil || body.Kind == nil {
		failure(c, ErrInvalidInput)
		return
	}
	description := ""
	if body.Description != nil {
		description = *body.Description
	}
	unit, err := s.Create(c.Request.Context(), Input{ParentID: *body.ParentID, Name: *body.Name, Kind: *body.Kind, Description: description})
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(http.StatusCreated, unit)
}
func failure(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrUnauthenticated):
		c.JSON(http.StatusUnauthorized, gin.H{"code": "unauthenticated"})
	case errors.Is(err, ErrForbidden):
		c.JSON(http.StatusForbidden, gin.H{"code": "forbidden"})
	case errors.Is(err, ErrInvalidInput):
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_input"})
	case errors.Is(err, ErrInvalidQuery):
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_query"})
	case errors.Is(err, ErrUnitVersion):
		c.JSON(http.StatusConflict, gin.H{"code": "organization_version_conflict"})
	case errors.Is(err, ErrInvalidMove):
		c.JSON(http.StatusConflict, gin.H{"code": "invalid_organization_move"})
	case errors.Is(err, ErrMembershipVersion):
		c.JSON(http.StatusConflict, gin.H{"code": "membership_version_conflict"})
	case errors.Is(err, ErrInactivePermissionScope):
		c.JSON(http.StatusConflict, gin.H{"code": "inactive_permission_scope"})
	case errors.Is(err, ErrDuplicate):
		c.JSON(http.StatusConflict, gin.H{"code": "organization_name_taken"})
	case errors.Is(err, ErrInactiveScopeScanLimit):
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "inactive_scope_scan_limit"})
	case errors.Is(err, ErrQueryTooBroad):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"code": "query_too_broad"})
	default:
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "organization_admin_unavailable"})
	}
}

// update accepts an omitted parent_id to preserve a possibly hidden parent.
func (h *Handler) update(c *gin.Context) {
	s, ok := h.authenticate(c)
	if !ok {
		return
	}
	headers := c.Request.Header.Values("X-Keel-Request")
	if len(headers) != 1 || headers[0] != "1" {
		c.JSON(http.StatusForbidden, gin.H{"code": "csrf_rejected"})
		return
	}
	if c.Request.URL.RawQuery != "" {
		failure(c, ErrInvalidQuery)
		return
	}
	var body struct {
		Name        *string `json:"name"`
		Kind        *string `json:"kind"`
		Description *string `json:"description"`
		ParentID    *string `json:"parent_id"`
		Version     *int64  `json:"version"`
	}
	err := httpjson.Decode(c.Writer, c.Request, 8192, &body)
	switch {
	case errors.Is(err, httpjson.ErrJSONRequired):
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"code": "json_required"})
		return
	case errors.Is(err, httpjson.ErrTooLarge):
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"code": "body_too_large"})
		return
	case err != nil:
		failure(c, ErrInvalidInput)
		return
	}
	if body.Name == nil || body.Kind == nil || body.Description == nil || body.Version == nil || *body.Version < 1 {
		failure(c, ErrInvalidInput)
		return
	}
	result, err := s.Update(c.Request.Context(), c.Param("id"), UpdateInput{Name: *body.Name, Kind: *body.Kind, Description: *body.Description, ParentID: body.ParentID, Version: *body.Version})
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
