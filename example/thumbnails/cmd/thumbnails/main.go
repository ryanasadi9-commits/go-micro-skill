package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/yourorg/thumbnails/internal/application"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		// Startup and shutdown errors are written for operators: they name
		// settings and operations, never secret values.
		slog.Error("thumbnails stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// After the first signal, restore default handling: a second signal
	// kills the process instead of waiting for the drain.
	context.AfterFunc(ctx, stop)

	app, err := application.New()
	if err != nil {
		return err
	}
	return app.Run(ctx)
}
