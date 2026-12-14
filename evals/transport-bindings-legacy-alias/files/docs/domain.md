# Orders: domain

## Glossary

| Term | Meaning | In code | On the wire |
|---|---|---|---|
| Order | A customer's request to buy units of one SKU. | `Order` | `order_id` |
| Place | Create an order in status PLACED. | `PlaceOrder` | `placeOrder`, RPC `PlaceOrder` |
| Cancel | Move a PLACED order to CANCELLED. Cancelling never deletes. | `CancelOrder` | `cancelOrder`, RPC `CancelOrder` |
| Mark paid | Record that a payment captured a PLACED order, which moves it to PAID. | `MarkOrderPaid` | RPC `MarkOrderPaid` |
| Idempotency key | The caller's name for one intent; every retry of it carries the same key. | `IdempotencyKey` | header `Idempotency-Key` |

## Use cases

| Use case | HTTP | RPC |
|---|---|---|
| `PlaceOrder` | `POST /v1/orders` | `PlaceOrder` |
| `CancelOrder` | `POST /v1/orders/{id}/cancel` | `CancelOrder` |
| `GetOrder` | `GET /v1/orders/{id}` | `GetOrder` |
| `MarkOrderPaid` | | `MarkOrderPaid` |

`internal/drift/drift_test.go` checks this table against the code.
