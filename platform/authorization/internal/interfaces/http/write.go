package http

import (
	"net/http"
	"net/url"
	"strconv"

	"errors"
	"github.com/gin-gonic/gin"
	"github.com/nexxus-io/keel/foundation/httpjson"
)

const maxRoleBody = 128 << 10

type rolePayload struct {
	Name        *string   `json:"name"`
	Permissions *[]string `json:"permissions"`
	Scope       *Scope    `json:"scope"`
}
type revisionPayload struct {
	rolePayload
	Version *int64 `json:"version"`
}
type statusPayload struct {
	Version *int64 `json:"version"`
	Enabled *bool  `json:"enabled"`
}

func (p rolePayload) input() (RoleInput, bool) {
	if p.Name == nil || p.Permissions == nil || p.Scope == nil {
		return RoleInput{}, false
	}
	return RoleInput{Name: *p.Name, Permissions: *p.Permissions, Scope: *p.Scope}, true
}
func (h *Handler) writeSession(c *gin.Context) (Session, bool) {
	s, ok := h.authenticate(c)
	if !ok {
		return nil, false
	}
	values := c.Request.Header.Values("X-Keel-Request")
	if len(values) != 1 || values[0] != "1" {
		c.JSON(http.StatusForbidden, gin.H{"code": "csrf_rejected"})
		return nil, false
	}
	return s, true
}
func noQuery(c *gin.Context) bool {
	if c.Request.URL.RawQuery != "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_query"})
		return false
	}
	return true
}
func (h *Handler) create(c *gin.Context) {
	s, ok := h.writeSession(c)
	if !ok || !noQuery(c) {
		return
	}
	var body rolePayload
	if !decodeBody(c, &body) {
		return
	}
	input, ok := body.input()
	if !ok {
		failure(c, ErrInvalidInput)
		return
	}
	role, err := s.CreateRole(c.Request.Context(), input)
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(http.StatusCreated, role)
}
func (h *Handler) revise(c *gin.Context) {
	s, ok := h.writeSession(c)
	if !ok || !noQuery(c) {
		return
	}
	var body revisionPayload
	if !decodeBody(c, &body) {
		return
	}
	input, ok := body.rolePayload.input()
	if !ok || body.Version == nil || *body.Version < 1 {
		failure(c, ErrInvalidInput)
		return
	}
	role, err := s.ReviseRole(c.Request.Context(), c.Param("id"), *body.Version, input)
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(http.StatusOK, role)
}
func (h *Handler) setEnabled(c *gin.Context) {
	s, ok := h.writeSession(c)
	if !ok || !noQuery(c) {
		return
	}
	var body statusPayload
	if !decodeBody(c, &body) {
		return
	}
	if body.Version == nil || *body.Version < 1 || body.Enabled == nil {
		failure(c, ErrInvalidInput)
		return
	}
	role, err := s.SetRoleEnabled(c.Request.Context(), c.Param("id"), *body.Version, *body.Enabled)
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(http.StatusOK, role)
}
func (h *Handler) delete(c *gin.Context) {
	s, ok := h.writeSession(c)
	if !ok {
		return
	}
	values, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || len(values) != 1 || len(values["version"]) != 1 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_query"})
		return
	}
	version, err := strconv.ParseInt(values.Get("version"), 10, 64)
	if err != nil || version < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_query"})
		return
	}
	if err := s.DeleteRole(c.Request.Context(), c.Param("id"), version); err != nil {
		failure(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
func decodeBody(c *gin.Context, out any) bool {
	err := httpjson.Decode(c.Writer, c.Request, maxRoleBody, out)
	switch {
	case err == nil:
		return true
	case errors.Is(err, httpjson.ErrJSONRequired):
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"code": "json_required"})
	case errors.Is(err, httpjson.ErrTooLarge):
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"code": "body_too_large"})
	default:
		failure(c, ErrInvalidInput)
	}
	return false
}
