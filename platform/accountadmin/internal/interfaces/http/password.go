package http

import (
	"github.com/gin-gonic/gin"
	"net/http"
)

func (h *Handler) resetPassword(c *gin.Context) {
	session, ok := h.writeSession(c)
	if !ok {
		return
	}
	if c.Request.URL.RawQuery != "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_query"})
		return
	}
	var body struct {
		Version           *int64  `json:"version"`
		TemporaryPassword *string `json:"temporary_password"`
	}
	if !decodeBody(c, &body) {
		return
	}
	if body.Version == nil || *body.Version < 0 || body.TemporaryPassword == nil {
		failure(c, ErrInvalidInput)
		return
	}
	if err := session.ResetPassword(c.Request.Context(), c.Param("id"), *body.Version, *body.TemporaryPassword); err != nil {
		failure(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
