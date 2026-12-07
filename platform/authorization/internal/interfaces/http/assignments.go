package http

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type assignmentsPayload struct {
	Version *int64    `json:"version"`
	RoleIDs *[]string `json:"role_ids"`
}

func (h *Handler) getAssignments(c *gin.Context) {
	s, ok := h.authenticate(c)
	if !ok || !noQuery(c) {
		return
	}
	result, err := s.GetAssignments(c.Request.Context(), c.Param("id"))
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
func (h *Handler) replaceAssignments(c *gin.Context) {
	s, ok := h.writeSession(c)
	if !ok || !noQuery(c) {
		return
	}
	var body assignmentsPayload
	if !decodeBody(c, &body) {
		return
	}
	if body.Version == nil || *body.Version < 0 || body.RoleIDs == nil {
		failure(c, ErrInvalidInput)
		return
	}
	result, err := s.ReplaceAssignments(c.Request.Context(), c.Param("id"), *body.Version, *body.RoleIDs)
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
