// Package http adapts account administration to HTTP.
package http

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nexxus-io/keel/foundation/module"
)

var (
	ErrUnauthenticated        = errors.New("unauthenticated")
	ErrForbidden              = errors.New("forbidden")
	ErrInvalidInput           = errors.New("invalid input")
	ErrLoginTaken             = errors.New("login taken")
	ErrInvalidQuery           = errors.New("invalid query")
	ErrQueryTooBroad          = errors.New("query too broad")
	ErrVersionConflict        = errors.New("account version conflict")
	ErrProfileVersionConflict = errors.New("profile version conflict")
)

type Account struct {
	ID    string `json:"id"`
	Login string `json:"login"`
}
type Authenticator interface {
	Authenticate(context.Context, string) (Session, error)
}
type Session interface {
	Create(context.Context, string, string) (Account, error)
	List(context.Context, Query) (Page, error)
	SetEnabled(context.Context, string, int64, bool) (StatusResult, error)
	ResetPassword(context.Context, string, int64, string) error
	UpdateProfile(context.Context, string, Profile) (int64, error)
}
type Profile struct {
	DisplayName, Email, Phone string
	Version                   int64
}
type StatusResult struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
	Version int64  `json:"version"`
	Changed bool   `json:"changed"`
}
type Query struct {
	Search, After string
	Limit         int
}
type AccountSummary struct {
	ID                  string `json:"id"`
	Login               string `json:"login"`
	DisplayName         string `json:"display_name"`
	Email               string `json:"email"`
	Phone               string `json:"phone"`
	ProfileVersion      int64  `json:"profile_version"`
	Enabled             bool   `json:"enabled"`
	SuperAdmin          bool   `json:"super_admin"`
	MustChangePassword  bool   `json:"must_change_password"`
	Version             int64  `json:"version"`
	CanUpdate           bool   `json:"can_update"`
	CanChangeStatus     bool   `json:"can_change_status"`
	CanResetPassword    bool   `json:"can_reset_password"`
	CanAssignRoles      bool   `json:"can_assign_roles"`
	MayManageMembership bool   `json:"may_manage_membership"`
}
type Page struct {
	Accounts  []AccountSummary `json:"accounts"`
	NextAfter string           `json:"next_after"`
	CanCreate bool             `json:"can_create"`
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
	if err := router.Handle(http.MethodPatch, "/:id/status", h.setEnabled); err != nil {
		return err
	}
	if err := router.Handle(http.MethodPut, "/:id/password", h.resetPassword); err != nil {
		return err
	}
	return router.Handle(http.MethodPut, "/:id/profile", h.updateProfile)
}
func (h *Handler) authenticate(c *gin.Context) (Session, bool) {
	headers := c.Request.Header.Values("Authorization")
	if len(headers) != 1 || !strings.HasPrefix(headers[0], "Bearer ") || len(headers[0]) <= len("Bearer ") || len(headers[0]) > 8192 {
		failure(c, ErrUnauthenticated)
		return nil, false
	}
	session, err := h.auth.Authenticate(c.Request.Context(), strings.TrimPrefix(headers[0], "Bearer "))
	if err != nil {
		failure(c, err)
		return nil, false
	}
	return session, true
}
func (h *Handler) create(c *gin.Context) {
	session, ok := h.writeSession(c)
	if !ok {
		return
	}
	if c.Request.URL.RawQuery != "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_query"})
		return
	}
	var body struct {
		Login           *string `json:"login"`
		InitialPassword *string `json:"initial_password"`
	}
	if !decodeBody(c, &body) {
		return
	}
	if body.Login == nil || body.InitialPassword == nil {
		failure(c, ErrInvalidInput)
		return
	}
	account, err := session.Create(c.Request.Context(), *body.Login, *body.InitialPassword)
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(http.StatusCreated, account)
}
func (h *Handler) writeSession(c *gin.Context) (Session, bool) {
	session, ok := h.authenticate(c)
	if !ok {
		return nil, false
	}
	clients := c.Request.Header.Values("X-Keel-Request")
	if len(clients) != 1 || clients[0] != "1" {
		c.JSON(http.StatusForbidden, gin.H{"code": "csrf_rejected"})
		return nil, false
	}
	return session, true
}
func failure(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrUnauthenticated):
		c.JSON(http.StatusUnauthorized, gin.H{"code": "unauthenticated"})
	case errors.Is(err, ErrForbidden):
		c.JSON(http.StatusForbidden, gin.H{"code": "forbidden"})
	case errors.Is(err, ErrInvalidInput):
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_input"})
	case errors.Is(err, ErrLoginTaken):
		c.JSON(http.StatusConflict, gin.H{"code": "login_taken"})
	case errors.Is(err, ErrInvalidQuery):
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_query"})
	case errors.Is(err, ErrQueryTooBroad):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"code": "query_too_broad"})
	case errors.Is(err, ErrProfileVersionConflict):
		c.JSON(http.StatusConflict, gin.H{"code": "profile_version_conflict"})
	case errors.Is(err, ErrVersionConflict):
		c.JSON(http.StatusConflict, gin.H{"code": "account_version_conflict"})
	default:
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "account_admin_unavailable"})
	}
}
