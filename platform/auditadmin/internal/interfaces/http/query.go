// Package http adapts the audit query use case to HTTP.
package http

import (
	"context"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/platform/auditadmin/internal/application"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var ErrUnauthenticated = errors.New("unauthenticated")
var ErrForbidden = errors.New("forbidden")
var ErrInvalidQuery = errors.New("invalid query")

type Session interface {
	List(context.Context, application.Query) (application.Page, error)
}
type Authenticator interface {
	Authenticate(context.Context, string) (Session, error)
}
type Handler struct{ auth Authenticator }

func New(auth Authenticator) (*Handler, error) {
	if auth == nil {
		return nil, errors.New("authenticator required")
	}
	return &Handler{auth: auth}, nil
}
func (h *Handler) Register(r module.Router) error {
	r.Use(func(c *gin.Context) { c.Header("Cache-Control", "no-store"); c.Next() })
	return r.Handle(http.MethodGet, "/events", h.list)
}
func (h *Handler) list(c *gin.Context) {
	headers := c.Request.Header.Values("Authorization")
	if len(headers) != 1 || !strings.HasPrefix(headers[0], "Bearer ") || len(headers[0]) <= 7 || len(headers[0]) > 8192 {
		failure(c, ErrUnauthenticated)
		return
	}
	session, err := h.auth.Authenticate(c.Request.Context(), strings.TrimPrefix(headers[0], "Bearer "))
	if err != nil {
		failure(c, err)
		return
	}
	values, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		failure(c, ErrInvalidQuery)
		return
	}
	for key, v := range values {
		if (key != "actor_id" && key != "action" && key != "before" && key != "since" && key != "until" && key != "limit") || len(v) != 1 {
			failure(c, ErrInvalidQuery)
			return
		}
	}
	q := application.Query{ActorID: values.Get("actor_id"), Action: values.Get("action"), Limit: 20}
	if v, ok := values["limit"]; ok {
		n, e := strconv.Atoi(v[0])
		if e != nil || n < 1 || n > 100 {
			failure(c, ErrInvalidQuery)
			return
		}
		q.Limit = n
	}
	if v, ok := values["before"]; ok {
		if v[0] == "" || strings.Trim(v[0], "0123456789") != "" {
			failure(c, ErrInvalidQuery)
			return
		}
		n, e := strconv.ParseInt(v[0], 10, 64)
		if e != nil || n < 1 {
			failure(c, ErrInvalidQuery)
			return
		}
		q.Before = n
	}
	for _, pair := range []struct {
		name string
		dest **time.Time
	}{{"since", &q.Since}, {"until", &q.Until}} {
		if v, ok := values[pair.name]; ok {
			timestamp, e := time.Parse(time.RFC3339Nano, v[0])
			if e != nil {
				failure(c, ErrInvalidQuery)
				return
			}
			*pair.dest = &timestamp
		}
	}
	page, err := session.List(c.Request.Context(), q)
	if err != nil {
		failure(c, err)
		return
	}
	entries := make([]gin.H, 0, len(page.Entries))
	for _, e := range page.Entries {
		entries = append(entries, gin.H{"id": strconv.FormatInt(e.ID, 10), "actor_id": e.ActorID, "action": e.Action, "target_kind": e.TargetKind, "target_id": e.TargetID, "occurred_at": e.OccurredAt.UTC().Format(time.RFC3339Nano)})
	}
	next := ""
	if page.NextBefore > 0 {
		next = strconv.FormatInt(page.NextBefore, 10)
	}
	c.JSON(http.StatusOK, gin.H{"entries": entries, "next_before": next})
}
func failure(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrUnauthenticated):
		c.JSON(401, gin.H{"code": "unauthenticated"})
	case errors.Is(err, ErrForbidden):
		c.JSON(403, gin.H{"code": "forbidden"})
	case errors.Is(err, ErrInvalidQuery):
		c.JSON(400, gin.H{"code": "invalid_query"})
	default:
		c.JSON(503, gin.H{"code": "audit_unavailable"})
	}
}
