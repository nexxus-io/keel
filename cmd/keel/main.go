package main

import (
	"log"

	"github.com/nexxus-io/keel/internal/bootstrap"
)

func main() {
	if err := bootstrap.Run(); err != nil {
		log.Fatal(err)
	}
}
