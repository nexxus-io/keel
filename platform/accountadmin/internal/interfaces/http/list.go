package http

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"net/url"
	"strconv"
)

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
	if value, ok := values["limit"]; ok {
		n, err := strconv.Atoi(value[0])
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
