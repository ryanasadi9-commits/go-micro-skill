// Command wishlists serves the wishlist API on :8080.
package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/acme/wishlists/internal/httpapi"
	"github.com/acme/wishlists/internal/wishlist"
)

func main() {
	srv := &http.Server{
		Addr:              ":8080",
		Handler:           httpapi.NewHandler(wishlist.NewStore()),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("wishlists stopped", "err", err)
		os.Exit(1)
	}
}
