// Package module defines the contract between an application and its modules.
// Modules are selected by the composition root at startup, not dynamically loaded.
package module

import (
	"context"

	"github.com/gin-gonic/gin"
)

// Module owns its routes and lifecycle. Start must clean up its own resources
// if it returns an error. Stop must tolerate cancellation and partial shutdown,
// including being called after Start panics. Modules must separately handle
// panics in goroutines they start.
type Module interface {
	Name() string
	// HTTPPrefix is an absolute, exclusive namespace; empty means no HTTP routes.
	HTTPPrefix() string
	Requires() []string
	RegisterRoutes(Router) error
	Start(context.Context) error
	Stop(context.Context) error
}

// BoundDependencies declares the exact module instances injected into a
// consumer. A strict host requires this declaration for every module with
// dependencies; a legacy host validates it when present. Implementations must
// return one non-nil pointer module for each name returned by Requires.
// This is an assembly consistency check, not a security sandbox.
type BoundDependencies interface {
	DependencyBindings() []Module
}

// Router only exposes a module's own URL namespace, not the root Gin engine.
type Router interface {
	Use(...gin.HandlerFunc)
	Handle(method, relativePath string, handlers ...gin.HandlerFunc) error
}

// Readiness is optional; a failure keeps the process live but makes it unready.
type Readiness interface{ Ready(context.Context) error }
