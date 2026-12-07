package http

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/nexxus-io/keel/foundation/httpjson"
)

type MembershipSelection struct {
	Primary       string
	Organizations []string
}
type MembershipSet struct {
	Version       int64
	Primary       string
	Organizations []string
	Changed       bool
}

func (h *Handler) getMemberships(c *gin.Context) {
	s, ok := h.authenticate(c)
	if !ok {
		return
	}
	if c.Request.URL.RawQuery != "" {
		failure(c, ErrInvalidQuery)
		return
	}
	m, err := s.GetMemberships(c.Request.Context(), c.Param("id"))
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"version": m.Version, "primary": m.Primary, "organizations": m.Organizations})
}
func (h *Handler) replaceMemberships(c *gin.Context) {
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
		Version       *int64    `json:"version"`
		Primary       *string   `json:"primary"`
		Organizations *[]string `json:"organizations"`
	}
	err := httpjson.Decode(c.Writer, c.Request, 128*1024, &body)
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
	if body.Version == nil || *body.Version < 0 || body.Primary == nil || body.Organizations == nil {
		failure(c, ErrInvalidInput)
		return
	}
	m, err := s.ReplaceMemberships(c.Request.Context(), c.Param("id"), *body.Version, MembershipSelection{Primary: *body.Primary, Organizations: *body.Organizations})
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"version": m.Version, "primary": m.Primary, "organizations": m.Organizations, "changed": m.Changed})
}
