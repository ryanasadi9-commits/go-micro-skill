# Notifications: changing the service

Where a change goes, which tests guide it, and which contracts and pages to update in the same change. [design.md](design.md#mapping-to-the-skeleton) maps the design onto the packages.

## Where a change goes

| Change | Packages | Tests that guide it |
|---|---|---|
| A rule about events, such as a new field or limit | `internal/domain`, `consumer.Event` in `adapter/inbound/consumer` | `domain/test/notification_test.go`; `consumer/test/asyncapi_test.go` until `api/asyncapi.yaml` shows it; `application/test/docs_test.go` until [events.md](events.md#limits) does |
| A step of the delivery | `internal/service` | `service/test/notification_test.go` |
| Retries and dead letters | `pkg/jetconsumer` | `jetconsumer/test/consumer_test.go`; `consumer/test/asyncapi_test.go` checks the reasons table |
| How the provider's API is called | `pkg/mailapi` | `mailapi/test/client_test.go`; `mailclient/test/docs_test.go` checks the answers table |
| Another store for the records | a new package under `adapter/outbound`, `internal/application`, `configs` | `repositorytest.DeliveryRepository`, run against the new adapter |
| Another mail provider | the same, implementing `client.MailClient` | `clienttest.MailClient`, run against a stub of the provider's API |
| A new setting | `configs`, the code that uses it | `configs/test/config_test.go` until [operations.md](operations.md#configuration) lists it |

A change that needs edits outside these packages changes a guarantee: say so in the change description, and update the port, its contract suite and the docs on purpose.

## Worked example: send some tenants' mail through a second provider

**The need.** Tenants whose data must stay in the EU need their mail sent by a provider in the EU. Every other tenant keeps the current provider.

**The design.**

- Routing by tenant is the simplest option. Every delivery goes to exactly one provider, so the idempotency key still protects it.
- Rejected: failing over to the second provider when the first is down. A send whose outcome is unknown at the first provider, then repeated at the second, could send two emails, because the providers do not share idempotency keys. The service refuses such a repeat as `OUTCOME_UNKNOWN`, so failover would turn an outage into dead letters, not into mail. It would need a way to know that the first provider never accepted the message.
- The router's `Provider(n)` names the tenant's provider. Moving a tenant from one provider to the other then dead-letters its deliveries in flight as `OUTCOME_UNKNOWN` instead of sending them twice.
- The routing table is configuration, not a business rule, so it lives in the wiring. A small router implements `client.MailClient` by asking the tenant's client.
- The record's provider reference names the provider, such as `eu:msg-81c2`, so that support knows where to look. Old records have no prefix and belong to the first provider.

**The packages it touches.**

| Package | Change |
|---|---|
| `internal/adapter/outbound/eumail` | the new adapter: it builds the second provider's request, sends its idempotency key in whatever header that API uses, and translates its answers into `domain.ErrMessageRejected` and `errs.ErrUnavailable`. Its test runs `clienttest.MailClient` against a stub of the provider's API. |
| `internal/adapter/outbound/mailrouter` | the router: a map from tenant to `client.MailClient`, a default, and the provider prefix on the reference. Its test runs `clienttest.MailClient` too. |
| `configs` | `EU_MAIL_BASE_URL`, `EU_MAIL_PROVIDER`, `EU_MAIL_API_KEY` (a `config.Secret`), `EU_MAIL_TIMEOUT`, `EU_MAIL_IDEMPOTENCY_WINDOW` and `EU_MAIL_TENANTS`, and the time-budget check against the shorter of the two windows |
| `internal/application` | build both clients and the router |
| `.golangci.yml` | nothing, unless the adapter needs a third-party module |
| `docs/operations.md` | the second provider's API, the new variables, a troubleshooting row |
| `README.md`, `docs/design.md` | the dependency, and the decision |
| `docs/adr/` | a decision record for routing by tenant, and why not failover |

**What it does not touch:** `internal/domain`, `internal/service`, the ports, `adapter/inbound/consumer` and `adapter/outbound/natskv`. The service still sees one `client.MailClient`.

**The tests that fail until the change is complete:**

1. `TestConfigurationTableMatchesTheCode` until [operations.md](operations.md#configuration) lists every new variable, and says which is required and secret.
2. `clienttest.MailClient` against the new adapter, until it keeps the port's promises: one message per key, refusals as `MESSAGE_REJECTED`, outages as `Unavailable`.
3. New tests of your own: the router sends each tenant to its provider, and the configuration refuses a tenant listed twice.

## Adding an adapter

A new implementation of an existing port needs four things and nothing else:

1. **The adapter**, in its own package under `internal/adapter/outbound`, which translates the technology's errors into the port's.
2. **The contract suite:** its test calls `repositorytest.DeliveryRepository` or `clienttest.MailClient`. Passing it is what makes the adapter correct.
3. **Wiring and configuration** in `internal/application` and `configs`, documented in [operations.md](operations.md).
4. **Docs:** the dependency in the [README](../README.md), and an ADR if it replaces a recorded decision.

## Contracts and pages to update

| When you change | Update |
|---|---|
| The event's fields or limits | `api/asyncapi.yaml`, [events.md](events.md#fields), and the domain constants |
| A reason, or whether it is retried | `api/asyncapi.yaml` (the header's values) and [events.md](events.md#dead-letters) |
| A setting | [operations.md](operations.md#configuration) |
| A step of the delivery | [flows.md](flows.md) |
| A decision | [design.md](design.md) and an ADR |

## Compatibility

[events.md](events.md#compatibility) holds the promises to producers. In short: add fields, never remove or rename them on the same subject; relax limits, never tighten them while producers may still publish events that met the old ones; never rename or reuse a reason.
