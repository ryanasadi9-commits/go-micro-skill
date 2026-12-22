# Orders: using the API

How to call the orders service over HTTP or gRPC and how to recover when a call fails. The authoritative contracts are [`api/openapi.yaml`](../api/openapi.yaml) for HTTP and [`orders/v1/orders.proto`](../../contracts/proto/orders/v1/orders.proto) for gRPC. This page explains what they cannot say: permissions, limits, error reasons, retries and compatibility. Tests replay every example on this page against the service, so they show real responses.

## Authentication

Every call except the health checks carries a JWT: `Authorization: Bearer <token>` over HTTP, the `authorization` metadata over gRPC. The service accepts a token when:

- it is signed with RS256, PS256, ES256 or EdDSA by a key from `AUTH_JWKS_URL`;
- `iss` equals `AUTH_ISSUER` and `aud` contains `AUTH_AUDIENCE`;
- `exp` is present and not past, and `iat` and `nbf`, when present, are not in the future, each with 30 seconds of leeway for clock skew;
- `sub` (the customer) and `tenant_id` (the tenant) each hold 1 to 255 bytes of UTF-8 without control characters;
- `permissions`, a list of strings, holds the operation's permission.

A token that fails any check gets 401. A valid token without the permission gets 403. The examples use two placeholder tokens for customers of one tenant: `alice-token` holds all three permissions, and `bob-token` holds only `orders.read`.

## Permissions

| Operation | HTTP | gRPC | Permission |
|---|---|---|---|
| Place an order | `POST /v1/orders` | `/orders.v1.OrderService/PlaceOrder` | `orders.place` |
| Cancel an order | `POST /v1/orders/{id}/cancel` | `/orders.v1.OrderService/CancelOrder` | `orders.cancel` |
| Read an order | `GET /v1/orders/{id}` | `/orders.v1.OrderService/GetOrder` | `orders.read` |
| Liveness | `GET /livez` | | public |
| Readiness | `GET /readyz` | | public |
| Health check | | `/grpc.health.v1.Health/Check` | public |
| Health list | | `/grpc.health.v1.Health/List` | public |
| Health watch | | `/grpc.health.v1.Health/Watch` | public |

Every order belongs to the customer who placed it. Another customer's order, even in the same tenant, reads as `ORDER_NOT_FOUND`, so callers cannot learn which IDs exist.

## Limits

| Limit | Value | Constant |
|---|---|---|
| Idempotency key | 1 to 128 bytes, any characters | `MaxIdempotencyKeyBytes` |
| Order ID | 1 to 64 characters from `A-Z a-z 0-9 _ -` | `MaxOrderIDBytes` |
| Items per order | 1 to 100 | `MaxItemsPerOrder` |
| SKU | 1 to 64 characters from `A-Z a-z 0-9 . _ -` | `MaxSKUBytes` |
| Quantity per item | 1 to 10000 | `MaxQuantity` |
| HTTP request body | 1 MiB by default (`HTTP_MAX_BODY_BYTES`) | |
| gRPC message | 4 MiB by default (`GRPC_MAX_RECV_BYTES`) | |

The key and order ID limits are part of the contract: they may be relaxed, never tightened. The item, SKU and quantity limits are business rules and may change in any release, so do not copy them into clients; handle the error reasons instead.

## Requests

- HTTP request bodies are one JSON object with only the fields in `api/openapi.yaml`. An unknown field, a second object or a wrong type gets `INVALID_JSON`, which catches typos in field names.
- Place and Cancel need an idempotency key: the `Idempotency-Key` header over HTTP, the `idempotency_key` field over gRPC.
- The request ID in gRPC's `meta.request_id`, 1 to 64 characters from `A-Z a-z 0-9 . _ -`, comes back in the response and appears in the service's logs. Any other value is ignored, and the response's is empty. It is for correlation only and never identifies the caller.

## Order statuses

| HTTP | gRPC | Meaning |
|---|---|---|
| `PLACED` | `ORDER_STATUS_PLACED` | Placed, and neither paid nor cancelled. The only status that Cancel accepts. |
| `PAID` | `ORDER_STATUS_PAID` | Paid. Final. No operation sets it yet. |
| `CANCELLED` | `ORDER_STATUS_CANCELLED` | Cancelled by the customer. Final. |

gRPC's zero value, `ORDER_STATUS_UNSPECIFIED`, is never sent. Treat a status you do not know as an unknown state.

## Errors

An HTTP error is a JSON body `{"error": {"reason": "...", "message": "..."}}`. A gRPC error is a status whose details hold a `google.rpc.ErrorInfo` with the reason and the domain `orders.yourorg.com`. Branch on the reason, never on the message, which is for people and may change.

| Reason | HTTP | gRPC | Meaning | What to do |
|---|---|---|---|---|
| `INVALID_JSON` | 400 | | The body is not one JSON object with only the documented fields. | Fix the body. |
| `REQUEST_TOO_LARGE` | 413 | | The body is larger than `HTTP_MAX_BODY_BYTES`. | Send a smaller body. |
| `INVALID_IDEMPOTENCY_KEY` | 400 | `INVALID_ARGUMENT` | The key is missing or longer than 128 bytes. | Send a key of 1 to 128 bytes. |
| `IDEMPOTENCY_KEY_REUSED` | 400 | `INVALID_ARGUMENT` | The key was already used for a different request. | Use a new key for a new request. Resend the original request to learn its outcome. |
| `INVALID_ORDER_ID` | 400 | `INVALID_ARGUMENT` | The order ID does not have the form of one. | Use an ID that Place returned. |
| `INVALID_ITEM_COUNT` | 400 | `INVALID_ARGUMENT` | The order has no items or more than 100. | Fix the items. |
| `INVALID_SKU` | 400 | `INVALID_ARGUMENT` | A SKU is empty, too long or has other characters. | Fix the SKU. |
| `INVALID_QUANTITY` | 400 | `INVALID_ARGUMENT` | A quantity is below 1 or above 10000. | Fix the quantity. |
| `ORDER_NOT_FOUND` | 404 | `NOT_FOUND` | No such order for this customer. | Do not retry. |
| `INVALID_STATUS_TRANSITION` | 400 | `FAILED_PRECONDITION` | The order's status does not allow the change, such as cancelling an order that is already cancelled. | Read the order. Do not retry. |
| `CONCURRENT_UPDATE` | 409 | `ABORTED` | A concurrent request got in the way, such as one with the same key that is still running. Nothing was recorded. | Retry with the same key after a short wait. |
| `UNAVAILABLE` | 503 | `UNAVAILABLE` | The database is unavailable or too slow. | Retry later, with backoff and the same key. |
| `SERVER_DRAINING` | | `UNAVAILABLE` | The server is restarting and ended an open stream, such as a health watch. | Reconnect. |

### Failures without a reason

These come from authentication and from the transport, before or around the use case:

| HTTP | gRPC | Message | What to do |
|---|---|---|---|
| 401 | `UNAUTHENTICATED` | missing or invalid credentials | Get a new token. HTTP responses also carry `WWW-Authenticate: Bearer`. |
| 403 | `PERMISSION_DENIED` | permission denied | Do not retry: the token lacks the permission. |
| 503 | `UNAVAILABLE` | authentication temporarily unavailable | Retry later with the same key. |
| 504 | `DEADLINE_EXCEEDED` | deadline exceeded | The outcome is unknown: retry with the same key to learn it. |
| 500 | `INTERNAL` | internal error | Retry a few times with backoff and the same key, then report it. |

Unknown HTTP paths and methods get the plain-text 404 and 405 responses of Go's `net/http`, not this JSON body.

## Retries and idempotency

Place and Cancel are safe to retry with the same idempotency key. The key is scoped to the tenant, the customer and the operation.

- **A retry of a request that succeeded** returns the recorded outcome: the same order ID and the status that the first attempt returned, even if the order has changed since or a later release has tightened the rules.
- **A request that failed** records nothing. Retrying it with the same key runs it again.
- **A lost response** (a timeout, a dropped connection, a 504) leaves the outcome unknown. Retry with the same key: you get the outcome if the first attempt committed, or a new attempt if it did not.
- **The same key with a different request** fails with `IDEMPOTENCY_KEY_REUSED`. For Place, the request is the list of items in its order; for Cancel, the order ID.
- **Two concurrent requests with one key** create one order. The second waits for the first, up to `DB_LOCK_TIMEOUT`, then returns its outcome or `CONCURRENT_UPDATE`.
- Get is a read: retry it freely.
- **A retry has a time limit.** Keys are kept for `IDEMPOTENCY_RETENTION`, 7 days by default, and then deleted. A retry that arrives later runs as a new request, so give up long before that ([operations.md](operations.md#idempotency-key-retention)).

Retry with exponential backoff and jitter, starting around 100 ms, and give up after a few attempts or when your own deadline passes. Retry only `CONCURRENT_UPDATE`, `UNAVAILABLE`, 500, 503, 504 and lost responses.

## Deadlines

The service gives each HTTP request up to `HTTP_REQUEST_TIMEOUT` (10 s by default) and each gRPC call up to `GRPC_CALL_TIMEOUT` (10 s by default). A shorter gRPC deadline from the client wins. Database statements stop after `DB_STATEMENT_TIMEOUT` (5 s) and lock waits after `DB_LOCK_TIMEOUT` (2 s), so a slow database fails with `UNAVAILABLE` or `CONCURRENT_UPDATE` before the request runs out of time. Give your client a timeout a little longer than the server's, and treat a client-side timeout as a lost response.

## Pagination

There is no list operation, so nothing is paginated.

## Compatibility

- The version is in the HTTP path (`/v1/`) and the protobuf package (`orders.v1`). Within a version, fields, values, reasons and routes are never renamed, removed or reused.
- New response fields, new error reasons and new statuses may appear within a version. Ignore fields you do not know, handle an unknown reason by its status code, and treat an unknown status as an unknown state.
- New request fields are optional. The HTTP server rejects fields it does not know, so send only the fields of the version you call.

## Examples

These requests run in order against one service. IDs are generated, so yours will differ.

### Place an order

```http
POST /v1/orders HTTP/1.1
Authorization: Bearer alice-token
Idempotency-Key: 5f1c7e0a-9a4b-4c1e-8f7d-2b6a1e3c9d40
Content-Type: application/json

{"items": [{"sku": "BOOK-42", "quantity": 2}, {"sku": "PEN-7", "quantity": 1}]}
```

```http
HTTP/1.1 201 Created
Content-Type: application/json

{"order_id": "N7QK4XW2RZ5TBJ3MVE6HCYDAPL", "status": "PLACED"}
```

### Retry it after a lost response

The same key and items return the same order instead of a second one.

```http
POST /v1/orders HTTP/1.1
Authorization: Bearer alice-token
Idempotency-Key: 5f1c7e0a-9a4b-4c1e-8f7d-2b6a1e3c9d40
Content-Type: application/json

{"items": [{"sku": "BOOK-42", "quantity": 2}, {"sku": "PEN-7", "quantity": 1}]}
```

```http
HTTP/1.1 201 Created
Content-Type: application/json

{"order_id": "N7QK4XW2RZ5TBJ3MVE6HCYDAPL", "status": "PLACED"}
```

### Reuse the key for different items

```http
POST /v1/orders HTTP/1.1
Authorization: Bearer alice-token
Idempotency-Key: 5f1c7e0a-9a4b-4c1e-8f7d-2b6a1e3c9d40
Content-Type: application/json

{"items": [{"sku": "BOOK-42", "quantity": 3}]}
```

```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{"error": {"reason": "IDEMPOTENCY_KEY_REUSED", "message": "idempotency key was already used for a different request"}}
```

### Break a business rule

```http
POST /v1/orders HTTP/1.1
Authorization: Bearer alice-token
Idempotency-Key: b6991dec-c51a-434f-8a89-f646d21371fa
Content-Type: application/json

{"items": [{"sku": "BOOK-42", "quantity": 0}]}
```

```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{"error": {"reason": "INVALID_QUANTITY", "message": "quantity must be 1 to 10000"}}
```

### Misspell a field

```http
POST /v1/orders HTTP/1.1
Authorization: Bearer alice-token
Idempotency-Key: 508d9af7-feee-453f-974e-ea41cd323ed3
Content-Type: application/json

{"items": [{"sku": "BOOK-42", "qty": 2}]}
```

```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{"error": {"reason": "INVALID_JSON", "message": "request body must be one JSON object with only the documented fields"}}
```

### Read the order

```http
GET /v1/orders/N7QK4XW2RZ5TBJ3MVE6HCYDAPL HTTP/1.1
Authorization: Bearer alice-token
```

```http
HTTP/1.1 200 OK
Content-Type: application/json

{"order_id": "N7QK4XW2RZ5TBJ3MVE6HCYDAPL", "status": "PLACED", "items": [{"sku": "BOOK-42", "quantity": 2}, {"sku": "PEN-7", "quantity": 1}]}
```

### Cancel it, then retry the cancel

```http
POST /v1/orders/N7QK4XW2RZ5TBJ3MVE6HCYDAPL/cancel HTTP/1.1
Authorization: Bearer alice-token
Idempotency-Key: c748f79f-f3ee-4f84-9915-dad9860e0ef2
```

```http
HTTP/1.1 200 OK
Content-Type: application/json

{"order_id": "N7QK4XW2RZ5TBJ3MVE6HCYDAPL", "status": "CANCELLED"}
```

```http
POST /v1/orders/N7QK4XW2RZ5TBJ3MVE6HCYDAPL/cancel HTTP/1.1
Authorization: Bearer alice-token
Idempotency-Key: c748f79f-f3ee-4f84-9915-dad9860e0ef2
```

```http
HTTP/1.1 200 OK
Content-Type: application/json

{"order_id": "N7QK4XW2RZ5TBJ3MVE6HCYDAPL", "status": "CANCELLED"}
```

### Cancel it again with a new key

A new key is a new intent, and a cancelled order cannot be cancelled.

```http
POST /v1/orders/N7QK4XW2RZ5TBJ3MVE6HCYDAPL/cancel HTTP/1.1
Authorization: Bearer alice-token
Idempotency-Key: 7401f5a9-6590-4436-943e-1268aaaa8d1d
```

```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{"error": {"reason": "INVALID_STATUS_TRANSITION", "message": "the order's current status does not allow this change"}}
```

### Read another customer's order

```http
GET /v1/orders/N7QK4XW2RZ5TBJ3MVE6HCYDAPL HTTP/1.1
Authorization: Bearer bob-token
```

```http
HTTP/1.1 404 Not Found
Content-Type: application/json

{"error": {"reason": "ORDER_NOT_FOUND", "message": "order not found"}}
```

### Use an ID of the wrong form

```http
GET /v1/orders/order.42 HTTP/1.1
Authorization: Bearer alice-token
```

```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{"error": {"reason": "INVALID_ORDER_ID", "message": "order id must be 1 to 64 characters from A-Z, a-z, 0-9, '_' and '-'"}}
```

### Place without the permission

```http
POST /v1/orders HTTP/1.1
Authorization: Bearer bob-token
Idempotency-Key: 92e96c39-ea3d-4480-ac01-11b8a64d7163
Content-Type: application/json

{"items": [{"sku": "BOOK-42", "quantity": 1}]}
```

```http
HTTP/1.1 403 Forbidden
Content-Type: application/json

{"error": {"message": "permission denied"}}
```

### Call without a token

```http
GET /v1/orders/N7QK4XW2RZ5TBJ3MVE6HCYDAPL HTTP/1.1
```

```http
HTTP/1.1 401 Unauthorized
Content-Type: application/json
WWW-Authenticate: Bearer

{"error": {"message": "missing or invalid credentials"}}
```

## RPC guide (gRPC)

The gRPC API serves the same use cases as HTTP: `orders.v1.OrderService` in [`orders/v1/orders.proto`](../../contracts/proto/orders/v1/orders.proto). The proto has no comments: its names and this guide describe it. Go clients import `github.com/yourorg/contracts/gen/orders/v1`.

| RPC | Request | Response | Idempotency key |
|---|---|---|---|
| `PlaceOrder` | `PlaceOrderRequest` | `PlaceOrderResponse` | required |
| `CancelOrder` | `CancelOrderRequest` | `CancelOrderResponse` | required |
| `GetOrder` | `GetOrderRequest` | `GetOrderResponse` | |

- **Permissions** are in [Permissions](#permissions). The server also serves the standard `grpc.health.v1.Health` service without a credential. It does not serve reflection, so give tools the proto files.
- **Errors** are in [Errors](#errors). `CONCURRENT_UPDATE` maps to `ABORTED`, which tells clients to retry the whole operation.
- **Deadlines:** set one on every call. The server caps unary calls at `GRPC_CALL_TIMEOUT`.
- **Connections** last about `GRPC_MAX_CONNECTION_AGE` (30 min, with some jitter), plus a grace of `GRPC_MAX_CONNECTION_AGE_GRACE` (15 s) for the calls in flight. The client reconnects on its own. One connection carries at most `GRPC_MAX_STREAMS_PER_CONN` (100) concurrent calls.
- **Shutdown:** a draining server reports `NOT_SERVING` on the health service and ends open health watches with `UNAVAILABLE` and reason `SERVER_DRAINING`.

### Fields

A field name means the same in every message that has it.

| Field | Meaning |
|---|---|
| `meta` | Correlation data: the `request_id` of [Requests](#requests). |
| `request_id` | The client's correlation ID. A response echoes it, or leaves it empty when the request's was not valid. |
| `idempotency_key` | One per intended order or cancellation ([Limits](#limits), [Retries and idempotency](#retries-and-idempotency)). |
| `items` | The order's items, in the order they were placed. In `PlaceOrderRequest`, that order is part of the request that the key identifies. |
| `sku` | The product's stock-keeping unit ([Limits](#limits)). |
| `quantity` | Units of the SKU ([Limits](#limits)). |
| `order_id` | The ID that `PlaceOrder` generated ([Limits](#limits)). |
| `status` | The order's status ([Order statuses](#order-statuses)). `PlaceOrder` and `CancelOrder` return the status their first attempt recorded, also on a replay after the order has changed. |
| `order` | The order as it is now. |

### Examples

These calls use [grpcurl](https://github.com/fullstorydev/grpcurl) against a local run, from the `orders` directory of this repository. They run in order against one service, as the HTTP examples do.

```sh
grpcurl -plaintext -import-path ../contracts/proto -proto orders/v1/orders.proto \
  -H 'authorization: Bearer alice-token' \
  -d '{"meta": {"request_id": "req-7f3a"}, "idempotency_key": "5055d0c6-e56a-4503-9984-13c759a8718c", "items": [{"sku": "BOOK-42", "quantity": 2}]}' \
  localhost:50051 orders.v1.OrderService/PlaceOrder
```

```json
{
  "meta": {"requestId": "req-7f3a"},
  "orderId": "N7QK4XW2RZ5TBJ3MVE6HCYDAPL",
  "status": "ORDER_STATUS_PLACED"
}
```

```sh
grpcurl -plaintext -import-path ../contracts/proto -proto orders/v1/orders.proto \
  -H 'authorization: Bearer alice-token' \
  -d '{"order_id": "N7QK4XW2RZ5TBJ3MVE6HCYDAPL"}' \
  localhost:50051 orders.v1.OrderService/GetOrder
```

```json
{
  "meta": {},
  "order": {
    "orderId": "N7QK4XW2RZ5TBJ3MVE6HCYDAPL",
    "status": "ORDER_STATUS_PLACED",
    "items": [{"sku": "BOOK-42", "quantity": 2}]
  }
}
```

A failed call returns a status. This is the `google.rpc.Status` that the client receives, as JSON:

```sh
grpcurl -plaintext -import-path ../contracts/proto -proto orders/v1/orders.proto \
  -H 'authorization: Bearer alice-token' \
  -d '{"idempotency_key": "dcaf1433-d765-41db-9cb1-fcd74da535a3", "items": [{"sku": "BOOK-42", "quantity": 0}]}' \
  localhost:50051 orders.v1.OrderService/PlaceOrder
```

```json
{
  "code": 3,
  "message": "quantity must be 1 to 10000",
  "details": [
    {
      "@type": "type.googleapis.com/google.rpc.ErrorInfo",
      "reason": "INVALID_QUANTITY",
      "domain": "orders.yourorg.com"
    }
  ]
}
```
