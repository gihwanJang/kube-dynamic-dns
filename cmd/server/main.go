package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"kube-dynamic-dns/internal/bootstrap"
)

// SIGINT/SIGTERM을 받으면 graceful shutdown 한다.
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := bootstrap.Run(ctx)
	stop()
	if err != nil {
		log.Fatal(err)
	}
}
