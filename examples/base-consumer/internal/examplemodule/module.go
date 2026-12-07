// Package examplemodule demonstrates one project-owned, optional module.
package examplemodule

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/nexxus-io/keel/foundation/module"
)

type Module struct{}

func (*Module) Name() string                { return "example" }
func (*Module) HTTPPrefix() string          { return "/api/v1/example" }
func (*Module) Requires() []string          { return nil }
func (*Module) Start(context.Context) error { return nil }
func (*Module) Stop(context.Context) error  { return nil }
func (*Module) RegisterRoutes(r module.Router) error {
	return r.Handle(http.MethodGet, "/hello", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"message": "example module"})
	})
}
