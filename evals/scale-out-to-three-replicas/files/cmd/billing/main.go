package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/acme/billing/internal/httpapi"
	"github.com/acme/billing/internal/jobs"
	"github.com/acme/billing/internal/relay"
	"github.com/acme/billing/internal/store"
)

type bus struct {
	url    string
	client *http.Client
}

func (b bus) Publish(ctx context.Context, subject string, payload []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.url+"/"+subject, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	res, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("publish %s: status %d", subject, res.StatusCode)
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		slog.Error("billing stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := sql.Open("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	s := &store.Store{DB: db}
	publisher := bus{url: os.Getenv("BUS_URL"), client: &http.Client{Timeout: 5 * time.Second}}
	go jobs.Renewals(ctx, s)
	go (&relay.Relay{Outbox: s, Publisher: publisher}).Run(ctx)
	srv := &http.Server{Addr: ":8080", Handler: httpapi.List(s), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		_ = srv.Shutdown(context.Background())
	}()
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
