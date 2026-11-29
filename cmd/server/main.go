package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"kube-dynamic-dns/internal/bootstrap"
)

// On SIGINT/SIGTERM, the server shuts down gracefully.
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := bootstrap.Run(ctx)
	stop()
	if err != nil {
		log.Fatal(err)
	}
}
