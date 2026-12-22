# Orders: changing the service

How to add a use case or an adapter without touching unrelated code, which tests guide you, and which contracts and pages to update in the same change. [domain.md](domain.md#architecture) explains the layers.

## Where a change goes

| Change | Packages | Tests that guide it |
|---|---|---|
| A business rule, such as a new limit | `internal/domain` | `domain/test/order_test.go`; `application/test/docs_test.go` checks the limits table |
| A new use case | `port/inbound/commands`, `service`, the inbound adapters that expose it | `service/test/order_test.go`, the adapter tests, the docs tests |
| A new HTTP route | `adapter/inbound/httpapi` and `api/openapi.yaml` | `httpapi/test/openapi_test.go` |
| A new RPC | `contracts/proto/orders/v1`, regenerated `contracts/gen`, `adapter/inbound/grpcapi` | `grpcapi/test/server_test.go` fails until the RPC has a policy; `grpcapi/test/rpcguide_test.go` until [api.md](api.md#rpc-guide-grpc) lists it and its new fields, and the [use-case table](domain.md#use-cases-from-entry-point-to-outcome) binds it |
| A legacy published name, such as an RPC `VoidOrder` kept for older clients of `CancelOrder` | the contract, with the operation marked deprecated; the adapter, with a handler that calls the existing use case; the use-case table and the glossary in [domain.md](domain.md#published-names) | `grpcapi/test/rpcguide_test.go` or `httpapi/test/openapi_test.go` until the table binds the name to the use case it invokes. No new use case, so the service and its tests do not change. |
| Another store | a new package under `adapter/outbound`, `internal/application`, `configs` | `repositorytest.OrderRepository`, run against the new adapter |
| A change to how calls are served, keys are kept or jobs run | the package in `pkg/` | its tests in `pkg/.../test`, then the adapter and docs tests |
| A new setting | `configs`, the code that uses it | `configs/test/config_test.go` until [operations.md](operations.md#configuration) lists it |

A change that needs edits outside these packages is a sign that it changes a guarantee: say so in the change description, and update the port, its contract suite and the docs on purpose.

## Worked example: mark an order paid

**The need.** A payment service must record that it captured the payment of an order, so the order moves from PLACED to PAID. The domain already allows that change; no use case performs it.

**The design.**

- The use case is `MarkOrderPaid`. The payment service calls it over gRPC with permission `orders.mark_paid`. It is a service, not the customer, so the customer ID comes in the request, and the token proves only the tenant and the permission. Write that difference into [api.md](api.md#authentication).
- The payment's ID is the idempotency key: a payment that is reported twice marks the order once, and a replay returns PAID even after the order changes again.
- The repository's `UpdateOrder` already claims a key, locks the order, runs a rule and records the outcome. The guarantee is the same, so the port and its contract suite do not change.
- Simplest option: one RPC. An event from the payment service would decouple the two, at the price of a consumer and a dead-letter path; choose it when payments must not wait for orders to be up.

**The packages it touches.**

| Package | Change |
|---|---|
| `contracts/proto/orders/v1/orders.proto` | `rpc MarkOrderPaid(MarkOrderPaidRequest) returns (MarkOrderPaidResponse)`, with the fields `order_id`, `customer_id` and `payment_id`; then `buf generate`, `buf lint` and `buf breaking` |
| `internal/port/inbound/commands` | `MarkOrderPaid` on `OrderCommands`, with `MarkOrderPaidCommand` and `MarkOrderPaidResult` |
| `internal/service` | `MarkOrderPaid`: check the payment ID and the order ID, derive the scoped key from the tenant, `MarkOrderPaid` and the payment ID, then `UpdateOrder` with `o.MoveTo(domain.OrderPaid)` |
| `internal/adapter/inbound/permission` and `grpcapi` | the constant for `orders.mark_paid`, the handler, its line in `Policies`, and `MarkOrderPaid` on the test fake, which records the command like the others |
| `docs/api.md` | the permissions table, the RPC table, rows for `customer_id` and `payment_id` in the field table, the `PAID` row of the statuses table, and an example |
| `docs/flows.md` | a `MarkOrderPaid` section, and the lifecycle label of PLACED to PAID |
| `docs/domain.md` | the glossary, and a row in the use-case table that binds the RPC `MarkOrderPaid` and leaves the HTTP cell empty |

**What it does not touch:** `internal/domain` (the rule exists), `port/outbound/repository` and `adapter/outbound/postgres` (`UpdateOrder` covers it), `adapter/inbound/httpapi` (no HTTP caller, so no route: a use case needs one entry point of any kind), `internal/application` (the wiring is unchanged) and `configs`. The test fakes embed `commands.OrderCommands`, so they keep compiling without a stub.

**The tests that fail until the change is complete,** in the order you will meet them:

1. `go build ./...` fails until `OrderService` implements the new method.
2. `TestEveryRegisteredMethodHasAPolicy` fails until the RPC has a policy.
3. `TestRPCGuideMatchesTheService` and `TestPermissionsTableMatchesThePolicies` fail until [api.md](api.md#rpc-guide-grpc) lists the RPC and its permission, and `TestRPCGuideDescribesEveryField` until the [field table](api.md#fields) describes `customer_id` and `payment_id`.
4. `TestRPCsInvokeTheirUseCases` fails until the gRPC test fake records `MarkOrderPaid` and the use-case table binds the RPC to it. `TestUseCaseTableMatchesTheContracts` fails until the table has the row; the empty HTTP cell is fine.
5. `TestEveryUseCaseHasAFlow` and `TestFlowsShowTheirOwnUseCase` fail until [flows.md](flows.md) has the section, with a diagram that calls `MarkOrderPaid(...)` and shows only reasons the code returns. `TestLifecycleMatchesTheDomain` passes unchanged, because the transition existed.
6. New tests of your own: the service test for the replay and the wrong status, and a documented example that the docs test replays.

## Adding an adapter

A new implementation of an existing port, such as a different database, needs four things and nothing else:

1. **The adapter**, in its own package under `internal/adapter/outbound`. It implements `repository.OrderRepository` and translates the store's errors into `errs` classifications.
2. **The contract suite:** its test calls `repositorytest.OrderRepository(t, newRepo)`. Passing the suite is what makes it a correct implementation: atomic claims, replays, reuse detection and owner scoping.
3. **Wiring and configuration:** `internal/application` picks the implementation, `configs` gains its settings, and [operations.md](operations.md) documents them.
4. **Docs:** the dependencies in the [README](../README.md) and the trade-offs in [domain.md](domain.md#trade-offs), plus an ADR if it replaces a recorded decision.

The service, the domain and the inbound adapters do not change. If the new store cannot keep a guarantee of the port, change the port and its suite in a separate change, for every implementation.

A new inbound adapter, such as a message consumer, calls `commands.OrderCommands` the same way: it translates, authenticates and maps errors, and never reaches the domain or the repository.

## Contracts and pages to update

| You change | Update in the same change |
|---|---|
| A route, a field, a status code | `api/openapi.yaml`, the examples in [api.md](api.md#examples) and the [README](../README.md) |
| An RPC, a field or a status | `orders.proto`, regenerated code, the [RPC guide](api.md#rpc-guide-grpc) and [statuses](api.md#order-statuses) in api.md |
| An error reason, its kind or its message | the reasons table in [api.md](api.md#errors), or the internal reasons in [operations.md](operations.md#internal-reasons); examples that show the message |
| A limit | the limits table in [api.md](api.md#limits) and the schema values in `api/openapi.yaml` |
| A use case or a status change | [flows.md](flows.md), the use-case table in [domain.md](domain.md) |
| A published name: a route, an RPC or a legacy alias | the use-case table and the glossary's "On the wire" column in [domain.md](domain.md#published-names) |
| A setting | the configuration table in [operations.md](operations.md#configuration) |
| The schema | a new migration and the diagram in [operations.md](operations.md#data) |
| A decision with lasting trade-offs | a new ADR in [adr/](adr/) |

The tests named in each section fail when one of these is forgotten. They check facts, not prose: read the pages you touched once more before you finish.

## Compatibility and migrations

- **Protobuf:** `buf breaking` against the last release must pass. Never renumber, rename or reuse a field; mark removed ones `reserved`.
- **HTTP:** add optional fields and new routes; never rename or remove one within `v1`. A breaking change is a `/v2` route served next to `/v1` until no caller uses it.
- **Reasons:** never rename one or reuse it for another meaning. Changing the kind of a reason changes its status code, which is a contract change.
- **Schema:** expand, deploy, then contract in a later release ([operations.md](operations.md#migrations)).

## Decisions

- [0001: PostgreSQL holds orders and idempotency keys](adr/0001-postgresql-for-orders-and-keys.md)
- [0002: Claim the idempotency key before running the rules](adr/0002-claim-the-key-before-the-rules.md)

Write a new ADR for a decision that someone will want to revisit: what was decided, why, what it costs, and what would change it.
