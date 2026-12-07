// Package http adapts identity application use cases to Gin HTTP routes.
package http

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/nexxus-io/keel/foundation/httpjson"
	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/identity/internal/application"
)

const cookieName = "keel_refresh"
const cookiePath = "/api/v1/auth"

type Module struct {
	service      *application.Service
	secureCookie bool
	check        func(context.Context) error
}

func New(service *application.Service, secureCookie bool, check func(context.Context) error) (*Module, error) {
	if service == nil || check == nil {
		return nil, errors.New("identity service and readiness check are required")
	}
	return &Module{service: service, secureCookie: secureCookie, check: check}, nil
}
func (*Module) Name() string                      { return "identity" }
func (*Module) HTTPPrefix() string                { return cookiePath }
func (*Module) Requires() []string                { return nil }
func (m *Module) Start(ctx context.Context) error { return m.check(ctx) }
func (m *Module) Ready(ctx context.Context) error { return m.check(ctx) }
func (*Module) Stop(context.Context) error        { return nil }

func (m *Module) RegisterRoutes(router module.Router) error {
	router.Use(func(c *gin.Context) { c.Header("Cache-Control", "no-store"); c.Next() })
	for _, route := range []struct {
		method, path string
		handlers     []gin.HandlerFunc
	}{
		{http.MethodPost, "/login", []gin.HandlerFunc{requireClient, m.login}},
		{http.MethodPost, "/refresh", []gin.HandlerFunc{requireClient, m.refresh}},
		{http.MethodPost, "/logout", []gin.HandlerFunc{requireClient, m.logout}},
		{http.MethodPut, "/password", []gin.HandlerFunc{requireClient, m.changePassword}},
		{http.MethodGet, "/me", []gin.HandlerFunc{m.me}},
	} {
		if err := router.Handle(route.method, route.path, route.handlers...); err != nil {
			return err
		}
	}
	return nil
}

func requireClient(c *gin.Context) {
	values := c.Request.Header.Values("X-Keel-Request")
	if len(values) != 1 || values[0] != "1" {
		c.AbortWithStatusJSON(403, gin.H{"code": "csrf_rejected"})
		return
	}
	c.Next()
}

func (m *Module) login(c *gin.Context) {
	var body struct {
		Login    *string `json:"login"`
		Password *string `json:"password"`
	}
	if !decodeJSON(c, &body) {
		return
	}
	if body.Login == nil || body.Password == nil {
		c.JSON(400, gin.H{"code": "invalid_input"})
		return
	}
	result, err := m.service.Login(c.Request.Context(), *body.Login, *body.Password)
	if err != nil {
		failure(c, err)
		return
	}
	m.writeRefresh(c, result)
	c.Header("Cache-Control", "no-store")
	c.JSON(200, gin.H{"access_token": result.AccessToken, "token_type": "Bearer"})
}

func (m *Module) refresh(c *gin.Context) {
	cookies := c.Request.CookiesNamed(cookieName)
	if len(cookies) != 1 {
		failure(c, application.ErrInvalidSession)
		return
	}
	result, err := m.service.Refresh(c.Request.Context(), cookies[0].Value)
	if err != nil {
		failure(c, err)
		return
	}
	m.writeRefresh(c, result)
	c.Header("Cache-Control", "no-store")
	c.JSON(200, gin.H{"access_token": result.AccessToken, "token_type": "Bearer"})
}

func (m *Module) principal(c *gin.Context) (application.Principal, bool) {
	headers := c.Request.Header.Values("Authorization")
	if len(headers) != 1 || !strings.HasPrefix(headers[0], "Bearer ") || len(headers[0]) <= 7 || len(headers[0]) > 8192 {
		failure(c, application.ErrInvalidSession)
		return application.Principal{}, false
	}
	p, err := m.service.Authenticate(c.Request.Context(), strings.TrimPrefix(headers[0], "Bearer "))
	if err != nil {
		failure(c, err)
		return application.Principal{}, false
	}
	return p, true
}

func (m *Module) me(c *gin.Context) {
	p, ok := m.principal(c)
	if !ok {
		return
	}
	account, err := m.service.AccountInfo(c.Request.Context(), p)
	if err != nil {
		failure(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(200, gin.H{"account_id": account.ID, "login": account.Login, "super_admin": account.SuperAdmin, "must_change_password": account.MustChangePassword})
}

func (m *Module) logout(c *gin.Context) {
	p, ok := m.principal(c)
	if !ok {
		return
	}
	if err := m.service.Logout(c.Request.Context(), p); err != nil {
		failure(c, err)
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: cookieName, Path: cookiePath, HttpOnly: true, Secure: m.secureCookie, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	c.Header("Cache-Control", "no-store")
	c.Status(204)
}

func (m *Module) changePassword(c *gin.Context) {
	p, ok := m.principal(c)
	if !ok {
		return
	}
	var body struct {
		Current *string `json:"current_password"`
		Next    *string `json:"new_password"`
	}
	if !decodeJSON(c, &body) {
		return
	}
	if body.Current == nil || body.Next == nil {
		c.JSON(400, gin.H{"code": "invalid_input"})
		return
	}
	if err := m.service.ChangePassword(c.Request.Context(), p, *body.Current, *body.Next); err != nil {
		failure(c, err)
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: cookieName, Path: cookiePath, HttpOnly: true, Secure: m.secureCookie, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	c.Header("Cache-Control", "no-store")
	c.Status(204)
}

func decodeJSON(c *gin.Context, out any) bool {
	err := httpjson.Decode(c.Writer, c.Request, 8192, out)
	switch {
	case err == nil:
		return true
	case errors.Is(err, httpjson.ErrJSONRequired):
		c.JSON(415, gin.H{"code": "json_required"})
	case errors.Is(err, httpjson.ErrTooLarge):
		c.JSON(413, gin.H{"code": "body_too_large"})
	default:
		c.JSON(400, gin.H{"code": "invalid_input"})
	}
	return false
}

func (m *Module) writeRefresh(c *gin.Context, result application.LoginResult) {
	http.SetCookie(c.Writer, &http.Cookie{Name: cookieName, Value: result.RefreshToken, Path: cookiePath, HttpOnly: true, Secure: m.secureCookie, SameSite: http.SameSiteStrictMode, Expires: result.RefreshExpiresAt})
}

func failure(c *gin.Context, err error) {
	if errors.Is(err, application.ErrInvalidSession) || errors.Is(err, application.ErrInvalidCredentials) || errors.Is(err, application.ErrAccountNotFound) {
		c.JSON(401, gin.H{"code": "unauthenticated"})
		return
	}
	slog.Error("identity operation unavailable", "error_type", fmtType(err))
	c.JSON(503, gin.H{"code": "identity_unavailable"})
}

func fmtType(err error) string { return fmt.Sprintf("%T", err) }
