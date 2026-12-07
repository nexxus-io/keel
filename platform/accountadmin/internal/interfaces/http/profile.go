package http

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (h *Handler) updateProfile(c *gin.Context) {
	session, ok := h.writeSession(c)
	if !ok {
		return
	}
	if c.Request.URL.RawQuery != "" {
		failure(c, ErrInvalidQuery)
		return
	}
	var body struct {
		DisplayName *string `json:"display_name"`
		Email       *string `json:"email"`
		Phone       *string `json:"phone"`
		Version     *int64  `json:"profile_version"`
	}
	if !decodeBody(c, &body) {
		return
	}
	if body.DisplayName == nil || body.Email == nil || body.Phone == nil || body.Version == nil || *body.Version < 1 {
		failure(c, ErrInvalidInput)
		return
	}
	version, err := session.UpdateProfile(c.Request.Context(), c.Param("id"), Profile{DisplayName: *body.DisplayName, Email: *body.Email, Phone: *body.Phone, Version: *body.Version})
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": c.Param("id"), "profile_version": version})
}
