# catalog

The product catalog behind the admin panel and the storefront.

## Conventions

- The API gateway authenticates every caller and sets `X-Tenant-ID`. This service trusts that header, rejects requests without it, and passes the tenant to every store call.
- Errors are JSON, `{"error": "message"}`, with the status code. Only `writeError` in `internal/httpapi` writes them, and only `statusOf` maps errors to codes.
- The store stamps times with its `now` function, so tests fix the clock.
- No dependencies outside the standard library.
- Run `go test ./...` before pushing.
