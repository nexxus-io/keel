package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"example.invalid/keel-consumer-example/internal/examplemodule"
	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/foundation/module"
	"github.com/nexxus-io/keel/foundation/server"
)

func main() {
	modules := []module.Module{}
	if os.Getenv("EXAMPLE_ENABLE_MODULE") == "1" {
		modules = append(modules, &examplemodule.Module{})
	}
	h, err := host.NewStrict(modules...)
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:18081")
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := server.Serve(ctx, listener, h, server.Options{}); err != nil {
		log.Fatal(err)
	}
}
