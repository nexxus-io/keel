package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/foundation/server"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, modules, err := assemble(ctx, os.Getenv("EXAMPLE_ENABLE_MODULE") == "1", os.Getenv("EXAMPLE_SYSTEM_CONFIG"), os.Getenv("EXAMPLE_MODULE_CONFIG"))
	if err != nil {
		log.Fatal(err)
	}
	h, err := host.NewStrict(modules...)
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		log.Fatal(err)
	}
	if err := server.Serve(ctx, listener, h, server.Options{ShutdownTimeout: time.Duration(cfg.ShutdownSeconds) * time.Second}); err != nil {
		log.Fatal(err)
	}
}
