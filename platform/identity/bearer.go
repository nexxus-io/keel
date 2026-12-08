package identity

import (
	"context"
	"errors"
	"strings"

	"github.com/gin-gonic/gin"
)

type principalContext struct{}

// Middleware authenticates a single bearer credential before entering an
// application handler. System and business modules can share the same runtime.
func (r *Runtime) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		values := c.Request.Header.Values("Authorization")
		if len(values) != 1 || len(values[0]) > 8192 {
			c.AbortWithStatusJSON(401, gin.H{"code": "unauthenticated"})
			return
		}
		credential, ok := strings.CutPrefix(values[0], "Bearer ")
		if !ok || credential == "" || strings.ContainsAny(credential, " \t\r\n") {
			c.AbortWithStatusJSON(401, gin.H{"code": "unauthenticated"})
			return
		}
		principal, err := r.Authenticate(c.Request.Context(), credential)
		switch {
		case errors.Is(err, ErrAccessExpired):
			c.AbortWithStatusJSON(401, gin.H{"code": "access_token_expired"})
		case errors.Is(err, ErrAccessRotated):
			c.AbortWithStatusJSON(401, gin.H{"code": "access_token_rotated"})
		case errors.Is(err, ErrInvalidSession):
			c.AbortWithStatusJSON(401, gin.H{"code": "unauthenticated"})
		case err != nil:
			c.AbortWithStatusJSON(503, gin.H{"code": "identity_unavailable"})
		default:
			c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), principalContext{}, principal))
			c.Next()
		}
	}
}

// CurrentPrincipal only accepts context injected by this runtime.
func (r *Runtime) CurrentPrincipal(ctx context.Context) (Principal, error) {
	p, _ := ctx.Value(principalContext{}).(Principal)
	if p.origin != r || r == nil {
		return Principal{}, ErrInvalidSession
	}
	return p, nil
}
