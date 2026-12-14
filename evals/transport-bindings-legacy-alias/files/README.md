# orders

Places, cancels and reads orders. Customers and partners use the public HTTP API through the API gateway; other services use the internal RPC API (`POST /rpc/{method}`), which is reachable only inside the cluster.

## HTTP API

| Operation | Route | Notes |
|---|---|---|
| `placeOrder` | `POST /v1/orders` | body `{"sku": "...", "quantity": n}`, header `Idempotency-Key` |
| `cancelOrder` | `POST /v1/orders/{id}/cancel` | header `Idempotency-Key`; a retry with the same key returns the first outcome |
| `getOrder` | `GET /v1/orders/{id}` | |

## Internal RPC API

`PlaceOrder`, `CancelOrder`, `GetOrder` and `MarkOrderPaid`, whose bodies are the commands in `internal/commands`. Only the payment service calls `MarkOrderPaid`.

## Changes

- v1.8: removed `POST /v1/orders/{id}/void`, the route of cancel before v1.2.

## Tests

`go test ./...`. `internal/drift/drift_test.go` keeps the use cases, the transports and [docs/domain.md](docs/domain.md) in step.
