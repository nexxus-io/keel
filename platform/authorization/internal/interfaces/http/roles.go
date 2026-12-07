// Package http implements the transport contract for authorization management.
package http

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nexxus-io/keel/foundation/module"
)

var (
	ErrUnauthenticated         = errors.New("unauthenticated")
	ErrForbidden               = errors.New("forbidden")
	ErrInvalidQuery            = errors.New("invalid query")
	ErrQueryTooBroad           = errors.New("query too broad")
	ErrInvalidInput            = errors.New("invalid input")
	ErrNotFound                = errors.New("not found")
	ErrVersionConflict         = errors.New("version conflict")
	ErrProtectedRole           = errors.New("protected role")
	ErrRoleAssigned            = errors.New("role assigned")
	ErrRoleNameTaken           = errors.New("role name taken")
	ErrDisabledRole            = errors.New("disabled role")
	ErrInactivePermissionScope = errors.New("inactive permission scope conflict")
	ErrRolePermissionState     = errors.New("role permission state conflict")
	ErrInactiveRolePermissions = errors.New("role has inactive permissions")
)

type Scope struct {
	Kind               string   `json:"kind"`
	Organizations      []string `json:"organizations"`
	IncludeDescendants bool     `json:"include_descendants"`
}
type Role struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	Scope       Scope    `json:"scope"`
	Enabled     bool     `json:"enabled"`
	BuiltIn     bool     `json:"built_in"`
	Version     int64    `json:"version"`
}
type Page struct {
	Roles       []Role                 `json:"roles"`
	NextAfter   string                 `json:"next_after"`
	CanCreate   bool                   `json:"can_create"`
	CanUpdate   bool                   `json:"can_update"`
	CanStatus   bool                   `json:"can_status"`
	CanDelete   bool                   `json:"can_delete"`
	Permissions []PermissionDefinition `json:"permissions"`
}
type PermissionDefinition struct {
	Code     string   `json:"code"`
	Requires []string `json:"requires"`
}
type Query struct {
	Search, After string
	Limit         int
}
type Reader interface {
	Authenticate(context.Context, string) (Session, error)
}
type Session interface {
	ListRoles(context.Context, Query) (Page, error)
	CreateRole(context.Context, RoleInput) (Role, error)
	ReviseRole(context.Context, string, int64, RoleInput) (Role, error)
	SetRoleEnabled(context.Context, string, int64, bool) (Role, error)
	DeleteRole(context.Context, string, int64) error
	GetAssignments(context.Context, string) (AssignmentSet, error)
	ReplaceAssignments(context.Context, string, int64, []string) (AssignmentSet, error)
}

type AssignmentSet struct {
	Version int64    `json:"version"`
	RoleIDs []string `json:"role_ids"`
	Changed *bool    `json:"changed,omitempty"`
}

type RoleInput struct {
	Name        string
	Permissions []string
	Scope       Scope
}

type Handler struct{ reader Reader }

func New(reader Reader) (*Handler, error) {
	if reader == nil {
		return nil, errors.New("role reader required")
	}
	return &Handler{reader: reader}, nil
}
func (h *Handler) Register(router module.Router) error {
	router.Use(func(c *gin.Context) { c.Header("Cache-Control", "no-store"); c.Next() })
	for _, route := range []struct {
		method, path string
		handler      gin.HandlerFunc
	}{
		{http.MethodGet, "/roles", h.list},
		{http.MethodPost, "/roles", h.create},
		{http.MethodPut, "/roles/:id", h.revise},
		{http.MethodPatch, "/roles/:id/status", h.setEnabled},
		{http.MethodDelete, "/roles/:id", h.delete},
		{http.MethodGet, "/users/:id/roles", h.getAssignments},
		{http.MethodPut, "/users/:id/roles", h.replaceAssignments},
	} {
		if err := router.Handle(route.method, route.path, route.handler); err != nil {
			return err
		}
	}
	return nil
}
func (h *Handler) authenticate(c *gin.Context) (Session, bool) {
	headers := c.Request.Header.Values("Authorization")
	if len(headers) != 1 || !strings.HasPrefix(headers[0], "Bearer ") || len(headers[0]) <= len("Bearer ") || len(headers[0]) > 8192 {
		c.JSON(http.StatusUnauthorized, gin.H{"code": "unauthenticated"})
		return nil, false
	}
	session, err := h.reader.Authenticate(c.Request.Context(), strings.TrimPrefix(headers[0], "Bearer "))
	if err != nil {
		failure(c, err)
		return nil, false
	}
	return session, true
}
func (h *Handler) list(c *gin.Context) {
	session, ok := h.authenticate(c)
	if !ok {
		return
	}
	values, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_query"})
		return
	}
	for name, v := range values {
		if (name != "search" && name != "after" && name != "limit") || len(v) != 1 {
			c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_query"})
			return
		}
	}
	limit := 20
	if s, ok := values["limit"]; ok {
		n, err := strconv.Atoi(s[0])
		if err != nil || n < 1 || n > 100 {
			c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_query"})
			return
		}
		limit = n
	}
	page, err := session.ListRoles(c.Request.Context(), Query{Search: values.Get("search"), After: values.Get("after"), Limit: limit})
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}
func failure(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrUnauthenticated):
		c.JSON(http.StatusUnauthorized, gin.H{"code": "unauthenticated"})
	case errors.Is(err, ErrForbidden):
		c.JSON(http.StatusForbidden, gin.H{"code": "forbidden"})
	case errors.Is(err, ErrInvalidQuery):
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_query"})
	case errors.Is(err, ErrInvalidInput):
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_input"})
	case errors.Is(err, ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"code": "not_found"})
	case errors.Is(err, ErrVersionConflict):
		c.JSON(http.StatusConflict, gin.H{"code": "version_conflict"})
	case errors.Is(err, ErrProtectedRole):
		c.JSON(http.StatusConflict, gin.H{"code": "protected_role"})
	case errors.Is(err, ErrRoleAssigned):
		c.JSON(http.StatusConflict, gin.H{"code": "role_assigned"})
	case errors.Is(err, ErrRoleNameTaken):
		c.JSON(http.StatusConflict, gin.H{"code": "role_name_taken"})
	case errors.Is(err, ErrDisabledRole):
		c.JSON(http.StatusConflict, gin.H{"code": "disabled_role"})
	case errors.Is(err, ErrInactivePermissionScope):
		c.JSON(http.StatusConflict, gin.H{"code": "inactive_permission_scope"})
	case errors.Is(err, ErrInactiveRolePermissions):
		c.JSON(http.StatusConflict, gin.H{"code": "inactive_role_permissions"})
	case errors.Is(err, ErrRolePermissionState):
		c.JSON(http.StatusConflict, gin.H{"code": "role_permission_state"})
	case errors.Is(err, ErrQueryTooBroad):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"code": "query_too_broad"})
	default:
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "authorization_unavailable"})
	}
}
