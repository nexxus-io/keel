package http

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/nexxus-io/keel/foundation/httpjson"
)

func (h *Handler) setEnabled(c *gin.Context) {
	session, ok := h.writeSession(c)
	if !ok {
		return
	}
	if c.Request.URL.RawQuery != "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_query"})
		return
	}
	var body struct {
		Version *int64 `json:"version"`
		Enabled *bool  `json:"enabled"`
	}
	if !decodeBody(c, &body) {
		return
	}
	if body.Version == nil || *body.Version < 0 || body.Enabled == nil {
		failure(c, ErrInvalidInput)
		return
	}
	result, err := session.SetEnabled(c.Request.Context(), c.Param("id"), *body.Version, *body.Enabled)
	if err != nil {
		failure(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
func decodeBody(c *gin.Context, out any) bool {
	err := httpjson.Decode(c.Writer, c.Request, 8192, out)
	switch {
	case errors.Is(err, httpjson.ErrJSONRequired):
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"code": "json_required"})
		return false
	case errors.Is(err, httpjson.ErrTooLarge):
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"code": "body_too_large"})
		return false
	case err != nil:
		failure(c, ErrInvalidInput)
		return false
	}
	return true
}
