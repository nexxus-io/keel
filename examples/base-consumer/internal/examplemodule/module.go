// Package examplemodule demonstrates one project-owned, optional module.
package examplemodule

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/nexxus-io/keel/foundation/module"
)

// Settings is owned by the consuming project, never by Keel.
type Settings struct {
	Message string `json:"message"`
}

func Defaults() Settings { return Settings{Message: "example module"} }
func Validate(s Settings) error {
	if strings.TrimSpace(s.Message) == "" || len(s.Message) > 128 {
		return errors.New("invalid example message")
	}
	return nil
}

type Module struct{ settings Settings }

func New(s Settings) *Module { return &Module{settings: s} }

func (*Module) Name() string                { return "example" }
func (*Module) HTTPPrefix() string          { return "/api/v1/example" }
func (*Module) Requires() []string          { return nil }
func (*Module) Start(context.Context) error { return nil }
func (*Module) Stop(context.Context) error  { return nil }
func (m *Module) RegisterRoutes(r module.Router) error {
	return r.Handle(http.MethodGet, "/hello", func(c *gin.Context) {
		message := m.settings.Message
		if message == "" {
			message = Defaults().Message
		}
		c.JSON(http.StatusOK, gin.H{"message": message})
	})
}
