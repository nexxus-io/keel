// Package server runs a module host with a bounded graceful shutdown.
package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/nexxus-io/keel/foundation/host"
)

type Options struct {
	ShutdownTimeout time.Duration
}

// Serve owns listener. It starts the modules, serves HTTP, marks readiness
// false on cancellation, drains requests, and stops modules in reverse order.
func Serve(ctx context.Context, listener net.Listener, h *host.Host, opts Options) error {
	if listener == nil || h == nil {
		return errors.New("listener and host are required")
	}
	defer listener.Close()
	if opts.ShutdownTimeout <= 0 {
		opts.ShutdownTimeout = 15 * time.Second
	}
	if err := h.Start(ctx); err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           http.NewCrossOriginProtection().Handler(h.Handler()),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(listener) }()
	var result error
	serveReturned := false
	select {
	case err := <-serveErr:
		serveReturned = true
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			result = fmt.Errorf("serve HTTP: %w", err)
		}
	case <-ctx.Done():
	}
	h.BeginShutdown()
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), opts.ShutdownTimeout)
	if err := srv.Shutdown(shutdownCtx); err != nil {
		result = errors.Join(result, fmt.Errorf("drain HTTP: %w", err), srv.Close())
	}
	cancel()
	if !serveReturned {
		if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
			result = errors.Join(result, fmt.Errorf("serve HTTP: %w", err))
		}
	}
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), opts.ShutdownTimeout)
	defer cancel()
	return errors.Join(result, h.Stop(stopCtx))
}
