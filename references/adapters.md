# Building adapters

Read this when you add or replace an adapter of any technology. The domain, the ports and the service import no transport, driver or vendor library, and depguard keeps it that way. So the adapters are the task's choice: [technology-selection](technology-selection.md) says how to choose, and this page how to build. Replacing one touches its package, `application`, `configs`, its tests and the pages that name it, as long as the new technology can honor the port's contract: what is atomic, what absence and a replay look like. If it cannot, the port changes, on purpose.

## What the examples show

| Role | Technology | Where |
|---|---|---|
| Inbound: request and response | gRPC and HTTP; HTTP only | `example/orders/internal/adapter/inbound/grpcapi` and `httpapi`; `example/thumbnails` |
| Inbound: events | NATS JetStream pull consumer | `example/notifications/internal/adapter/inbound/consumer` |
| Inbound: streams | gRPC server streams, SSE, WebSockets | [streaming](streaming.md) |
| Inbound: schedule | a binary that the platform's scheduler runs | [service-types](service-types.md#batch-and-scheduled-jobs) |
| Outbound: relational store | PostgreSQL | `example/orders/internal/adapter/outbound/postgres` |
| Outbound: key-value store | NATS JetStream KV, with claims that expire | `example/notifications/internal/adapter/outbound/natskv` |
| Outbound: remote API | HTTP, with an idempotency key | `example/notifications/internal/adapter/outbound/mailclient` |
| Outbound: nothing | no adapter at all | `example/thumbnails` |

The choice is a sentence in your answer. For `example/notifications` it reads: NATS JetStream, which the platform is assumed to run, carries the events; claims and records live in a NATS KV bucket, whose conditional create and TTL give the claim without a database; the mail provider's HTTP API deduplicates on the idempotency key.

Everything else has no tested example here: other databases, Kafka, RabbitMQ, cloud queues, caches, object stores, GraphQL, command-line tools. The contract below applies to them. Say that the adapter was not tested against the real technology if you did not, and test it before anyone relies on it.

## What every adapter does

Outbound adapters (stores, brokers they publish to, remote services):

- **Speak the port.** The port is written in domain terms. No driver, vendor or generated type appears in its signatures, in the values it returns or in its errors. A port that mirrors a driver's API is the wrong port.
- **Take `ctx` first and honor it.** Give every phase a limit (connect, request, statement, lock) and order the limits as SKILL.md §7 does, so the inner one fires first.
- **Provide the port's guarantees with the technology's own mechanism**, and name it in the adapter's doc comment: a constraint, a conditional write, a revision check, a lease ([guarantees and their mechanisms](technology-selection.md#guarantees-and-their-mechanisms)). If the technology has none for a guarantee, the design changes before the code is written.
- **Classify failures.** A transient one is `fmt.Errorf("%w: ...", errs.ErrUnavailable, err)`, a lost race is `errs.ErrConflict` or a domain error, and a refusal that retrying cannot fix is a domain error. Anything else stays internal. Remote error text never reaches callers.
- **State what happens on retry.** Say what is atomic, what the technology guarantees and what the adapter adds: a unique key, a conditional write, a claim and a record, an outbox, the provider's idempotency key ([idempotency](idempotency.md)). A timeout is an unknown outcome, not a failure. Use the native guarantees: a lookup that is only eventually consistent cannot protect a uniqueness rule.
- **Keep secrets and settings out of code.** Credentials are `config.Secret`. Settings are validated at startup, and a required dependency is checked before the service reports ready.
- **Release in order.** `application` closes the adapter after every inbound adapter has stopped.
- **Prove it against the real thing.** Test with a real instance or an embedded server, including an outage, a timeout, a duplicate and a conflict. A fake of the port serves the service's tests and proves nothing about the adapter.

Inbound adapters (transports, consumers, schedulers):

- **Authenticate, or state the trust boundary,** bound every input, translate it into a command, and translate the result and the errors back. No business rules and no storage.
- **Bound concurrency and recover panics** where the work starts. A panic is one failed request or message, not a dead process.
- **Run until `ctx` ends, then drain.** `Run(ctx)` stops taking work, finishes what it holds under a deadline and returns. If it cannot keep running, such as when the broker connection is gone for good, it returns an error and the process ends.
- **Settle each unit of work once.** A consumer acknowledges after durable acceptance, and a message that cannot succeed goes to a dead-letter path.

## Adding an adapter

1. **Write the port first**: the operation, its atomicity, and what absence and a replay look like. A capability that no port names yet, such as a cache, a blob store, a search index or a lock, gets its own package under `internal/port/outbound/`, named for the capability.
2. **Create the package** under `internal/adapter/outbound/` or `inbound/`, named for the technology and its role (`natskv`, `mailclient`, `grpcapi`), not for the library it imports. What would be the same in another service, such as a client for the provider's API or a consumer loop, goes in `pkg/`, and the adapter translates between it and the port (`mailclient` over `pkg/mailapi`, `consumer` over `pkg/jetconsumer`).
3. **Add its settings** to `configs`, with `env` tags, defaults and validation, including the order of the time limits.
4. **Wire it in `application`** and register what must be released.
5. **Extend depguard** in the one `.golangci.yml` at the repository root. The rules for `domain`, the ports and `service` are strict allow lists, so a new driver cannot reach them. The inbound-adapters rule is a deny list: add the driver of every store or remote service to it, unless an inbound adapter of that same technology uses it, as the consumer in `example/notifications` uses NATS. The example denies its database driver:

`example/.golangci.yml`

```yaml
            - pkg: github.com/jackc/pgx
              desc: storage code lives in an outbound adapter
```

6. **Test it** with the port's contract suite, if the port has one, and add the cases the technology makes possible, such as its timeouts. A port that gains a second implementation gets a suite then ([testing](testing.md#one-contract-suite-per-port)).
7. **Document it**: the dependency and what happens when it is unavailable in the README, its settings in the configuration table, the trade-off in the domain or design page, and an ADR when it replaces a recorded decision ([documentation](documentation.md#update-with-the-change)).

## What carries over from the references

- **Another SQL database.** [postgres](postgres.md) mixes what is general with what is PostgreSQL's. Keep the general rules: one repository method owns the atomic unit, no remote call inside it, conditional writes, constraints mapped to domain errors by name, and migrations that work with the release still running. Look up your engine's equivalent of the rest: isolation levels, row locks, session limits, error codes and row-level security.
- **A store that is not SQL.** Document its partition key, conditional writes, consistency, atomicity boundary and how stored shapes change between releases. [technology-selection](technology-selection.md#guarantees-and-their-mechanisms) maps each guarantee to mechanisms per kind of store, and [idempotency](idempotency.md#the-guarantee-in-any-store) does the same for keyed writes. `natskv` shows a claim built from a conditional create, a TTL and a revision check.
- **Another broker.** Take the settling rules, the dead-letter path, the worker bound and the shutdown from [service-types](service-types.md#event-driven-consumers-and-workers) and `example/notifications`. Check what the broker guarantees about redelivery, ordering and duplicates, because the deduplication you need depends on it.
- **Another remote API.** [http](http.md#outbound-http-clients) and [grpc](grpc.md#outbound-grpc-clients) cover clients, and `mailclient` classifies every status. Use the provider's idempotency support where it has one. Where it has none, reconcile before retrying.
- **A cache.** Keep it behind a port, put the tenant in every key, and state freshness and invalidation ([service-types](service-types.md#read-and-reporting-services)). The service stays correct with an empty cache.
