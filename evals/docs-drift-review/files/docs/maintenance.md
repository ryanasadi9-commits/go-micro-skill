# Orders: maintenance

## Where a change goes

| Change | Where | Tests |
|---|---|---|
| A limit | the constants in `internal/order/order.go`, and the glossary in [domain.md](domain.md) | `internal/order/order_test.go` |
| A status transition | `CancelOrder` in `internal/order/order.go`, and [flows.md](flows.md) | `internal/order/cancel_test.go` |
| A route, or a legacy name for one | `internal/httpapi/routes.go`, the README and the glossary's "On the wire" column | `internal/httpapi/routes_test.go` |
| The payment provider | `internal/payments/client.go` | |
