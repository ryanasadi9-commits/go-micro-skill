# orders

Places, cancels and reads orders. Placing an order authorizes its amount with the payment provider first.

| Route | Does |
|---|---|
| `POST /v1/orders` | place an order: body `{"items": [{"sku": "...", "quantity": n}]}` |
| `POST /v1/orders/{id}/cancel` | cancel a placed order |
| `POST /v1/orders/{id}/void` | deprecated: the route of cancel before v2, kept for partners on the old API |
| `GET /v1/orders/{id}` | read an order |

[docs/domain.md](docs/domain.md) has the terms and limits, [docs/flows.md](docs/flows.md) the flows, [docs/maintenance.md](docs/maintenance.md) where a change goes. `go test ./...` runs the tests.
