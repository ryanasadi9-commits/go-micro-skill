// Command search serves product search on :8080 from the catalog file named
// by CATALOG_FILE.
package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/acme/catalogsearch/internal/httpapi"
	"github.com/acme/catalogsearch/internal/search"
)

func main() {
	f, err := os.Open(os.Getenv("CATALOG_FILE"))
	if err != nil {
		slog.Error("open the catalog", "err", err)
		os.Exit(1)
	}
	ix, err := search.Load(f)
	_ = f.Close()
	if err != nil {
		slog.Error("load the catalog", "err", err)
		os.Exit(1)
	}
	srv := &http.Server{
		Addr:              ":8080",
		Handler:           httpapi.NewHandler(ix),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
	}
	// TODO: drain on SIGTERM.
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("search stopped", "err", err)
		os.Exit(1)
	}
}
