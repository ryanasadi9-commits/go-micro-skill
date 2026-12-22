# orders

The orders service lets a customer place an order, cancel it while it is still placed, and read it back. It serves these three use cases over HTTP and gRPC, and keeps orders and idempotency keys in PostgreSQL. A retry with the same idempotency key, within 7 days, never places or cancels twice.

## Boundaries

- **Owns:** orders, their items and status, and the idempotency keys of the requests that changed them.
- **Does not own:** identities and permissions (the token issuer), products and prices (an item names a SKU that this service does not look up), payment and delivery. No operation sets the PAID status yet.
- **Callers:** customers' clients, through a gateway or directly, each with a JWT from the configured issuer.

## Dependencies

| Dependency | Used for | When it is unavailable |
|---|---|---|
| PostgreSQL (tested with 16) | orders, items, idempotency keys | Startup fails. Afterwards requests fail with `UNAVAILABLE` and the service stays ready. |
| The token issuer's JWKS (`AUTH_JWKS_URL`) | verifying bearer tokens | Startup fails. Afterwards cached keys keep working; tokens signed with a new key get 401 until a refresh succeeds. |
| `github.com/yourorg/common` | errors, configuration, documentation checks in tests | |
| `github.com/yourorg/contracts` | the protobuf API and its generated code | |

## Run it locally

You need Go 1.26 or later, a PostgreSQL database and an issuer that can mint tokens with the claims in [docs/api.md](docs/api.md#authentication). This repository has no development issuer.

1. Create the schema, for example with the [golang-migrate](https://github.com/golang-migrate/migrate) CLI:

   ```sh
   migrate -path migrations/postgres -database "$DB_URL" up
   ```

2. Set the four required variables. Everything else has a default ([docs/operations.md](docs/operations.md#configuration)):

   ```sh
   export DB_URL='postgres://orders:secret@localhost:5432/orders?sslmode=disable'
   export AUTH_ISSUER='https://issuer.example.com/'
   export AUTH_AUDIENCE='orders'
   export AUTH_JWKS_URL='https://issuer.example.com/.well-known/jwks.json'
   ```

3. Start it. HTTP listens on `:8080` and gRPC on `:50051`:

   ```sh
   go run ./cmd/orders
   ```

## Test it

```sh
go test ./...
```

runs the unit, adapter and documentation tests, which live in a `test/` folder beside the code they cover. The PostgreSQL tests need `DB_TEST_URL` to name a database they may write to, and each creates and drops its own schema. Without it they fail; `go test -short ./...` leaves them out:

```sh
DB_TEST_URL='postgres://postgres@localhost:5432/postgres?sslmode=disable' go test ./...
```

Lint and the contract checks:

```sh
golangci-lint run
npx @redocly/cli lint api/openapi.yaml
```

## Example

Place an order, then read it. `alice-token` stands for a JWT that holds `orders.place` and `orders.read`. A test replays these requests against the service, so the responses are real.

```http
POST /v1/orders HTTP/1.1
Authorization: Bearer alice-token
Idempotency-Key: 3aa2b549-ce3f-4da3-aa16-1bc06b9ea383
Content-Type: application/json

{"items": [{"sku": "BOOK-42", "quantity": 2}]}
```

```http
HTTP/1.1 201 Created
Content-Type: application/json

{"order_id": "N7QK4XW2RZ5TBJ3MVE6HCYDAPL", "status": "PLACED"}
```

```http
GET /v1/orders/N7QK4XW2RZ5TBJ3MVE6HCYDAPL HTTP/1.1
Authorization: Bearer alice-token
```

```http
HTTP/1.1 200 OK
Content-Type: application/json

{"order_id": "N7QK4XW2RZ5TBJ3MVE6HCYDAPL", "status": "PLACED", "items": [{"sku": "BOOK-42", "quantity": 2}]}
```

## Documentation

| Page | For |
|---|---|
| [docs/domain.md](docs/domain.md) | the glossary, invariants, ownership, trust boundaries, architecture and trade-offs |
| [docs/api.md](docs/api.md) | callers: permissions, limits, errors, retries, compatibility, HTTP and gRPC examples |
| [api/openapi.yaml](api/openapi.yaml) | the HTTP contract |
| [orders.proto](../contracts/proto/orders/v1/orders.proto) | the gRPC contract |
| [docs/flows.md](docs/flows.md) | each use case step by step, and the order lifecycle |
| [docs/operations.md](docs/operations.md) | data, configuration, startup and shutdown, logs, troubleshooting, recovery, deployment |
| [docs/maintenance.md](docs/maintenance.md) | adding a use case or an adapter, what to update, compatibility |
| [docs/adr/](docs/adr/) | decisions and what would change them |
