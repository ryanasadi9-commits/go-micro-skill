---
name: go-microservice
description: Design, build, document and review Go microservices as engineer and architect, on a fixed ports-and-adapters skeleton with the technologies and design patterns chosen per task. Covers design sized to the task, technology and pattern selection, domain language and Go naming, layers, pkg and test layout, adapters, errors, tenant isolation, idempotent writes, consumers, jobs, scaling with replicas and data, streaming, stateless services, contract suites, and service documentation that tests keep true; the tested examples use gRPC, HTTP, PostgreSQL and NATS. Use when designing, writing, changing, documenting or reviewing a Go service, its contracts, storage, migrations, consumers, tests or docs (README, OpenAPI, AsyncAPI, flows, runbooks, ADRs), or choosing its technology or patterns.
---

# Go microservice rules

These rules make you a Go service's engineer and its architect. The architecture is fixed: the layout, the layers and their import direction, the error model, identity and tenant rules, bounded work, correctness with any number of replicas, shutdown and tests. The task chooses the rest: the design, each technology, the concurrency model, the deployment and the patterns, if any. What you deliver is code and documentation that a new teammate can understand, change safely and operate.

The examples in `example/` fill that skeleton three ways: a tenant-scoped orders service with gRPC, HTTP and PostgreSQL (`orders`), a stateless HTTP thumbnail service (`thumbnails`) and a NATS consumer that sends email through a provider (`notifications`). Each builds, passes its tests (against PostgreSQL and an embedded NATS server) and lint, and has the documentation its kind of service needs, checked against the code by tests. Their technologies illustrate the skeleton and are never a default: §1 says how to choose. An excerpt headed by an `example/...` path is copied from that file, so open the file when you need the full context. Replace `orders` and `github.com/yourorg` with your own names.

**How to read the rules.** Every rule is a requirement unless it says SHOULD (a default you may change for a stated reason) or MAY (an option). A rule that names a technology applies when the service uses it; what it protects applies with any technology, through that technology's own mechanism. The user's explicit requests and an existing project's conventions and published contracts take precedence: follow them, and say where you departed from this skill.

## 1. Size the task, then decide

Design in proportion to the task. When two rows fit, take the lighter and say what would move the task up.

| Task | Before code | Read |
|---|---|---|
| A review, a bug fix, a field, a query, a test | Read the code it touches and follow its conventions. State assumptions in a line. | this file and the area's reference |
| A new use case, endpoint, consumer, job or adapter in an existing service | A design paragraph: entry point, state owner, effects and their retries, the adapter chosen and why | [technology-selection](references/technology-selection.md) if it adds a technology |
| A new service; a new store, broker or protocol; a flow across services; a stated scale, latency or availability target; money or another effect that cannot be undone | A design note that weighs alternatives, before any code. A request for a design alone ends with the note. | [system-design](references/system-design.md), [technology-selection](references/technology-selection.md), [scaling](references/scaling.md) |

**Capabilities.** Whatever the size, establish the entry points, the owner of each piece of state, the trust boundary, the side effects and how each effect behaves when retried. Infer them from the request and the project, and state material assumptions. Never add a listener, store, broker, cache or dependency because an example has one: a service may have no storage, no server or no outbound dependency at all.

**Technology.** Choose an adapter for each entry point, store and remote dependency, with a reason in a sentence. What the user asked for comes first, then what the project and platform run, then the guarantees the requirements need, then operating cost and simplicity: among the options that meet every guarantee, the one with the fewest new moving parts. That an example uses a technology is never a reason to choose it. If the user's choice conflicts with the project, follow the user and name the cost; if it cannot meet a requirement, say so before building. Where the service's boundaries or the platform are open, ask or state what you assume.

**Patterns.** Use a pattern when the code has the problem it solves: a second variant, a guarantee that depends on it, a failure it handles. Otherwise write the plain version ([design-patterns](references/design-patterns.md)).

| Capability | Safeguards | Read |
|---|---|---|
| Every task | Layers, explicit dependencies, validation, bounded work, shutdown, safe errors, tests | this file |
| Any Go code you write or review | Names that explain, short parameter lists, no flag arguments, comments only for why, guarantees and hazards | [readable-code](references/readable-code.md) |
| Names of concepts and operations; a glossary; published names | One term per concept, business operation names, legacy names kept | [domain-language](references/domain-language.md) |
| Any change for review; a helper, an abstraction or a second implementation | A clear success path, one place per rule, contract suites, local changes, decisions | [maintainability](references/maintainability.md) |
| A new service, or behavior that callers, operators or maintainers see | The pages each kind of service needs, written from the code, kept true by tests | [documentation](references/documentation.md) |
| Building any adapter: store, broker, cache, remote API, transport | What every adapter does, and how to add one | [adapters](references/adapters.md) |
| A new service, or a change to its wiring, configuration or lifecycle | Startup and unwinding, config validation, servers, draining | [service-template](references/service-template.md) |
| Code that is not about this service: an external API's client, a server or consumer loop, a store helper | What goes in `pkg/`, what moves to a shared module | [maintainability](references/maintainability.md#shared-code-pkg-and-common) |
| More than one replica; a job, relay or consumer; a list, search or export; a table that grows | One run per replica set, retention, keyset pages, bounded retries, per-request cost | [scaling](references/scaling.md) |
| Protected operations | Verified caller, deny by default, tenant and owner scope | §7, [grpc](references/grpc.md), [http](references/http.md) |
| gRPC server or client | Access policies, status mapping, deadlines, health, drain, versioned contracts | [grpc](references/grpc.md), [shared-modules](references/shared-modules.md) |
| HTTP server or client | Body and time limits, recovery, JSON errors, readiness, client timeouts | [http](references/http.md) |
| Streams, long polling, WebSockets | Backpressure, limits, credential expiry, cancellation, draining, resume | [streaming](references/streaming.md) |
| PostgreSQL, or the general rules for another SQL database | Transactions, session limits, retries, migrations, tenant constraints | [postgres](references/postgres.md) |
| Retried effects, in any store | Proof of repeat safety, or deduplication by a stable identity | [idempotency](references/idempotency.md) |
| Consumers, jobs, workflows, gateways, reporting | Profile-specific rules | [service-types](references/service-types.md) |
| Tests, lint, CI | Test patterns, lint and CI configuration | [testing](references/testing.md) |

Read only what the task touches. A review or a focused change, such as a new RPC, a query or a migration, needs this file and that area's reference, and service-template only for a change to wiring, configuration or lifecycle. A stateless HTTP converter needs this file and http.md (`example/thumbnails`). A queue consumer needs service-types and idempotency (`example/notifications`), plus the reference for the store it writes to, if there is one. A new service also needs documentation and [scaling](references/scaling.md); a change to behavior needs its [table of pages to update](references/documentation.md#update-with-the-change).

## 2. Generation rules

1. Give a new service the layout (§3) and import rules (§4), filling only the parts it needs: what is about this service in `internal/`, what would work in any service in `pkg/`, and each package's tests in its `test/` folder. In an existing repository, work within its structure and leave unrelated code alone.
2. Declare business errors in `internal/domain/errors.go` with `errs.New` (§6). Map errors to statuses only in inbound adapters.
3. Take identity only from verified credentials. Refuse any operation that has no explicit access rule. Authorize every protected action, replays included.
4. Treat every inbound field as untrusted: bound sizes and counts, allowlist the characters of identifiers, check ranges.
5. Never build a query, command, key or URL by concatenating input: bind it (SQL parameters, the driver's filter types, path escaping). Enforce invariants that replicas share at the state owner with its own mechanism (a constraint, a lock, a conditional write, a single writer per key), never only in memory.
6. Document the retry behavior of every effect, including a response lost after a successful commit ([idempotency](references/idempotency.md)).
7. Inject what makes code nondeterministic: ID generators and clocks are constructor parameters.
8. Choose every technology from the task (§1): its requirements and guarantees, the infrastructure the project already runs, the operating cost and simplicity, never because an example uses it. Use Go 1.26 or newer and `log/slog`. Where the task leaves a choice open, SHOULD take the option with the fewest new moving parts, such as the standard library or a store the service already has, and state the assumption.
9. Use the domain's language: one term per concept in code, contracts, docs and tests, and operations named for what the business does (`CancelOrder`, not `DeleteOrder`). Keep published names (wire names, field numbers, subjects, database identifiers, reasons, shared Go APIs) unless a compatible migration is requested. Translate a vendor's terms in its adapter ([domain-language](references/domain-language.md)).
10. Write code that explains itself: names, types and small functions carry the meaning, so that a teammate understands it without comments (§5). Comment only what the code cannot say: why a choice was made, a guarantee that callers rely on (most often on an outbound port), or what breaks if someone changes it. Never restate a name or a signature, and do not add doc comments to exported names by habit. A `.proto` has no comments either: its names say what each element is, and the RPC guide in the service's API page says what names cannot, with a test that it covers every RPC, field and enum value. OpenAPI and AsyncAPI keep their descriptions, which are the reference their callers read. Leave generated code to its generator ([readable-code](references/readable-code.md)).
11. Add a cache, broker, tracing, reflection, library, abstraction or pattern only when a requirement calls for it, and say which requirement.
12. Write the service's documentation in its repository, from the code ([documentation](references/documentation.md)). Size it to what the service does differently: each fact once, a diagram only where there is a decision to show, and a design note that stays one or two pages as the code changes. Document implemented behavior; label assumptions, limitations and proposals; never invent endpoints, infrastructure, guarantees, secrets or test results.
13. When you write whole files, name each path outside its code block. When you edit a repository, change only what the task needs, and update the tests, contracts and docs of the changed behavior in the same change ([maintainability](references/maintainability.md#small-reviewable-changes)). Report the checks you actually ran (§12).
14. Write every part to be correct with any number of replicas and any amount of data: a job or relay claims each run, a query is bounded by a page or batch, every table has a retention rule, and no item's failure holds up the others ([scaling](references/scaling.md)).

## 3. Layout

```
<service>/
├── cmd/<binary>/main.go              # one directory per binary, named after the binary
├── configs/config.go                 # Config and Load(): defaults and validation
├── deployments/                      # optional: local dependencies, manifests, Makefile
├── migrations/<store>/               # only for a store with versioned schema changes
├── internal/                         # everything that is about this service
│   ├── application/app.go            # wiring and lifecycle only
│   ├── adapter/
│   │   ├── inbound/                  # one package per way in
│   │   │   ├── permission/           # names that the transports share
│   │   │   └── <transport>/          # grpcapi/, httpapi/, consumer/, wsapi/, cli/ ...
│   │   └── outbound/                 # one package per store, broker, cache or remote service
│   │       └── <technology>/         # postgres/, natskv/, mongodb/, s3blob/, mailclient/ ...
│   ├── port/
│   │   ├── inbound/commands/         # <area>.go: commands, results, <Area>Commands
│   │   └── outbound/<capability>/    # repository/, client/, publisher/, cache/, blobstore/ ...
│   ├── service/                      # base.go, mapper.go, <area>.go
│   └── domain/                       # errors.go, <entity>.go, <value>.go
├── pkg/<capability>/                 # what would work in any service: API clients, loops, helpers
├── api/                              # the published contract: openapi.yaml, asyncapi.yaml (protobuf lives in contracts)
├── docs/                             # domain, api, flows, operations, maintenance, adr/
├── .golangci.yml                     # one per repository, at its root
├── README.md                         # purpose, boundaries, run, test, an example, links to docs/
└── go.mod
```

Every package keeps its tests in a `test/` folder beside its files:

```
internal/service/
├── order.go
└── test/order_test.go                # package service_test
```

- **pkg.** A client for another system's API, a consumer or server loop, a database helper, a scheduler, an image routine: anything that would work unchanged in another service goes in `pkg/<capability>/`. It takes what it needs as parameters and never imports `internal/`, `configs` or `cmd`. The adapter in `internal/adapter/` stays, translating between the port's words and the package's (`mailclient` over `pkg/mailapi`). Code that a second service needs moves to the shared `common` module ([maintainability](references/maintainability.md#shared-code-pkg-and-common)).
- **test.** The folder holds `_test.go` files in package `<name>_test`, which see what the package exports. Pass clocks, generators and limits to constructors instead of reaching into private fields ([testing](references/testing.md#where-tests-live)).
- Leave unused slots out: no empty packages, placeholder implementations or dummy resources. `orders` fills the slots with gRPC, HTTP and PostgreSQL, `notifications` with a broker consumer, a key-value store and a vendor client, and `thumbnails` with HTTP alone and no outbound ports.
- Name an outbound port package for the capability the service needs (`repository`, `client`, `publisher`, `cache`, `blobstore`, `index`, `lock`), adding a name when none fits. Name an adapter package for its technology and role (`postgres`, `natskv`, `mailclient`), never after a library it would shadow: `grpcapi` and `httpapi`, not `grpc` or `http`.
- One published contract (a proto service, a group of routes, a family of events) maps to one `<Area>Commands` interface and one service struct, and every transport calls the same commands. Without a contract, group use cases by area.
- One repository port per aggregate. One repository operation may write several records atomically.
- Another runtime keeps the skeleton: a serverless handler or a command-line tool is one more inbound adapter, and `cmd` still calls only `application`.
- Keep test fixtures and manual call scripts out of `migrations/`, for example in `testdata/`.
- Keep a helper with one caller next to it. No `util`, `helpers` or `common` packages, in `internal/` or in `pkg/`: a package is named for what it does.
- Docs live with the code; a small service keeps every page as a README section, as `thumbnails` does ([documentation](references/documentation.md#the-pages)).

## 4. Layers and imports

```
cmd → application → adapter/inbound → port/inbound ← service → port/outbound ← adapter/outbound
                                                        └→ domain
adapters and application → pkg        (pkg imports nothing of the service)
```

| Package | May import, besides the standard library | Must not import |
|---|---|---|
| `domain` | `common/errs` | anything else, but a `pkg/` package without I/O that the lint names |
| `port/inbound/commands` | nothing | domain, adapters, generated code |
| `port/outbound/*` | `domain` | adapters, drivers, generated code |
| `service` | ports, `domain`, `common/errs`, a `pkg/` package without I/O that the lint names | adapters, drivers, generated code, `configs` |
| `adapter/inbound/*` | inbound ports, `permission`, contracts, `pkg`, `common`, `configs`, transport libraries | `domain`, `service`, outbound ports and adapters, drivers |
| `adapter/outbound/*` | outbound ports, `domain`, `pkg`, `common`, `configs`, drivers, vendor and contract clients | `service`, inbound ports and adapters |
| `pkg/*` | `common`, libraries, drivers, contracts | `internal`, `configs`, `cmd` |
| `application` | everything it wires | `cmd` |
| `cmd/<binary>` | `application` | everything else |

The depguard rules in the repository's one `.golangci.yml` ([testing](references/testing.md#lint-configuration)) enforce every row in CI, with separate rules for inbound and outbound ports. The compiler covers the rest: a `main` package cannot be imported.

What each layer does:

- **cmd** sets up logging, turns signals into context cancellation and exits nonzero on failure.
- **application** loads config, builds the dependencies, runs the long-running components (servers, consumers, relays, the job scheduler) and releases the dependencies in reverse order. If construction fails, it releases what it already opened.
- **Inbound adapters** authenticate, translate the request into a command, call the port, translate the result and map errors. They hold no business rules and touch no storage.
- **Inbound ports** are plain structs with primitive fields, plus the interface the transports call.
- **service** validates commands, decides what counts as a duplicate request, applies domain rules and coordinates ports.
- **domain** types keep their invariants and own the legal state transitions.
- **Outbound ports** state, in domain terms, the operations and the guarantees the service relies on (atomicity, consistency, ordering, freshness, absence, replay), never a technology.
- **Outbound adapters** provide those guarantees with their technology: storage, transactions, remote calls, deduplication and error classification, without inventing business policy.

## 5. Naming

| Thing | Pattern | Example |
|---|---|---|
| Inbound interface | `<Area>Commands` | `OrderCommands` |
| Command, result | `<Verb><Noun>Command`, `<Verb><Noun>Result` | `PlaceOrderCommand`, `PlaceOrderResult` |
| Service | `<Area>Service`, `New<Area>Service(deps...)` | `NewOrderService(repo, newID)` |
| Outbound port | `<Aggregate>Repository`, `<Name>Client`, `<Name>Publisher`, or a noun for another capability | `OrderRepository`, `ThumbnailCache` |
| Adapter type | the port's name; the package names the technology | `postgres.OrderRepository` |
| Transport handler | unexported | `orderServer`, `orderHandler` |
| Business error | `Err<Name>`, with an UPPER_SNAKE reason | `ErrOrderNotFound`, `ORDER_NOT_FOUND` |
| Enum | typed string; UPPER_SNAKE values stored as they are | `type OrderStatus string`, `OrderPlaced = "PLACED"` |
| Files | snake_case, one area per file | `order.go`, `idempotency.go` |
| Receivers | one or two letters, the same on every method of a type | `s`, `r`, `o` |
| Initialisms | one case throughout | `OrderID`, `JWKSURL`, `HTTP` |
| Idempotency key | proto `idempotency_key`, header `Idempotency-Key`, Go `IdempotencyKey` | keyed operations |

Accept small interfaces and return concrete types. Use one receiver kind per type, pointer receivers for types with identity or mutable state. Never copy a value that holds a mutex.

Names come from the glossary, and a use case keeps its name in the port, contract, permission, flow and tests. A name tells the reader at the call site what the thing is or does, so the call reads without opening its declaration ([readable-code](references/readable-code.md)):

- Precise words in the domain's terms (`claimDueDeliveries`, not `round` or `ProcessData`), with the unit when the type has none (`amountMinor`). No stutter (`postgres.PostgresOrderRepository`) and nothing the receiver already gives (`order.OrderIsValid()`).
- The field's words for technical things (`timeout`, `error`, `quota`, `limit`), never a private metaphor. A coined word stands for a business concept and is in the glossary.
- Short names only in short scopes, one meaning per name in a file, and conventional names kept for their convention (`w` is a writer).
- No boolean flag parameters, at most five parameters, and a struct with named fields where a caller could swap values of one type. A named constant for every number whose meaning is not obvious.
- One verb per kind of check: `Valid…` returns a bool, `Check…` an error, `Parse…` a value and an error.

## 6. Errors

A business error is an immutable `*errs.Error` with a kind, a published reason and a message that callers may see. Declare each one once, in `domain/errors.go`, as `ErrOrderNotFound = errs.New(errs.NotFound, "ORDER_NOT_FOUND", "order not found")`.

| Kind | gRPC | HTTP | Caller action |
|---|---|---|---|
| `Invalid` | InvalidArgument | 400 | Fix the input. Reusing a key for a different request is this kind. |
| `NotFound` | NotFound | 404 | Check the reference. Also used for resources outside the caller's visibility. |
| `FailedPrecondition` | FailedPrecondition | 400 | Change the state first. |
| `Conflict` | Aborted | 409 | Concurrent change: reload and retry the whole operation. |
| `AlreadyExists` | AlreadyExists | 409 | Use the existing resource or another identifier. |
| `Unavailable` | Unavailable | 503 | Transient: retry with backoff. |
| `ResourceExhausted` | ResourceExhausted | 429 | A limit for this caller, such as open streams or a rate, is used up: retry later, more slowly. |
| `Internal` (zero value) | Internal | 500 | None: the details are logged for operators. |

The HTTP column is the canonical `google.rpc` mapping, so gateways that transcode gRPC agree with it. Other inbound adapters map the same kinds in their own terms: the consumer in `example/notifications` dead-letters Invalid, NotFound, FailedPrecondition and AlreadyExists and retries the rest. Clients branch on the reason, not on the status. An existing API keeps its mapping.

Before business errors, the gRPC and HTTP adapters map `context.Canceled` to Canceled (HTTP 499) and `context.DeadlineExceeded` to DeadlineExceeded (504). `auth.ErrUnauthenticated` becomes Unauthenticated (401, with `WWW-Authenticate`), `auth.ErrPermissionDenied` PermissionDenied (403) and `auth.ErrUnavailable` Unavailable (503). Anything unrecognized is Internal with the bare message `internal error`.

- Reasons are published API. Never rename, reuse or remove one; add new ones. Internal errors get reasons too, for the logs.
- Callers get the message and, unless the kind is Internal, the reason: in `google.rpc.ErrorInfo` for gRPC, in `{"error": {"reason": ..., "message": ...}}` for HTTP. Callers never see wrapped causes, driver messages, queries, stack traces or another tenant's data.
- Messages are lowercase and have no trailing period. They say what is wrong and what is allowed, and never contain user input. Build them from the same constants the validation uses.
- Add context by wrapping: `fmt.Errorf("cancel order: %w", err)`. Business errors have unexported fields, so a shared value cannot be modified.
- Outbound adapters classify infrastructure failures, with the classification first so `errors.As` finds it before anything inside the cause: `fmt.Errorf("%w: %w", errs.ErrUnavailable, err)`. Map the store's refusals to domain errors: a unique constraint by its name, a failed conditional write, a revision mismatch. Anything unclassified stays internal.
- Never return a downstream error unchanged: translate it ([grpc](references/grpc.md), [http](references/http.md), [adapters](references/adapters.md)). The gRPC error interceptor passes through statuses only from grpc-go's own services, such as health.
- Report absence as an error, such as `domain.ErrOrderNotFound`, never as `nil, nil`.
- Compare with `errors.Is` and extract with `errors.As`. Check every error. Where you discard one on purpose, write `_ =` and say why.
- No panics on request paths. Only `main` exits.

Retry only when the operation is safe to repeat, the failure is transient and the budget allows it. A timeout does not prove that a write failed. Retries reuse the same idempotency key; never generate a new key to get past a mismatch.

## 7. Requests, identity and limits

- **Identity.** Mark each entry point public or protected. Take the tenant and principal only from verified credentials (an `auth.Verifier` from `pkg/auth`), never from request fields, metadata or unverified tokens. Correlation IDs are for logs only. A gateway strips identity headers it did not set.
- **Deny by default.** Every RPC and route has an access rule in one table. One without a rule is refused, and a test fails if a registered method has no rule ([grpc](references/grpc.md), [http](references/http.md)). An entry point without callers to verify, such as a consumer, states its trust boundary instead (`example/notifications`).
- **Tenant scope.** Every query, write, key, cache entry, event and job that touches tenant data includes the tenant, and the owner where one applies. Outside the caller's scope, return not found. Cross-tenant administrative access is explicit, authorized and audited.
- **Inputs.** Bound every size, count and range before doing expensive work. Allowlist the length and characters of every identifier, wherever it arrives: body, path, header, message or token claim. Stores and decoders reject some bytes (PostgreSQL rejects NUL and invalid UTF-8 in `text`), so an unchecked ID turns a bad request into a server error. Check arithmetic for overflow. Bound decompression as well as request size.
- **Budgets.** Every call, request and message has a deadline, and an earlier caller deadline still wins. Order the limits so the inner one fires first: each dependency's own timeouts < the request or message budget < the transport's own timeout. With PostgreSQL behind HTTP that is lock timeout < statement timeout < request budget < write timeout. Configuration validation checks the order at startup.
- **Shutdown.** On SIGTERM, stop taking work, finish or release what is in hand within `Timeout`, then cancel the rest. A server behind a load balancer first reports not ready and waits `DrainDelay`; a consumer stops fetching; a job stops where it can resume. All of it fits the platform's grace period (30 s by default on Kubernetes). A second signal kills the process.
- **Transport and secrets.** Protect traffic across trust boundaries with TLS or mTLS. The examples assume the platform terminates TLS in front of the listeners; otherwise configure server credentials. Load secrets from the environment or a secret store and hold them in `config.Secret`, which prints as `[REDACTED]`. Never commit or log them.
- **Context.** Pass `ctx` as the first argument through every layer. Check cancellation in long loops. Detached cleanup (`context.WithoutCancel`) gets its own short timeout and starts no new business work.

## 8. Logging and observability

- Use `log/slog`, with a JSON handler unless the platform expects another. Log one line per failed request or message at the inbound edge: the operation (RPC, route pattern, subject or job), outcome, reason, duration and validated request ID.
- Server-side failures log at Error with the error text, which was written for operators: the kinds Internal and Unavailable and anything unclassified, which in gRPC adds Unknown and DataLoss and in HTTP is every 5xx except 504. Client errors log at Info without it, and so do streams that a drain ended (`SERVER_DRAINING`), because a deploy is not a failure.
- A recovered panic logs its type and stack. Log the panic value only when it is a `runtime.Error`, because other values may hold request data.
- Never log secrets, tokens, request bodies, query parameters or personal data. Log route patterns, not paths that contain IDs. Metric labels are bounded: never request, customer or tenant IDs.
- Long-running processes report readiness separately from liveness. Workers report backlog age, failures and redeliveries; batch jobs report through their exit status.
- Metrics and traces use what the platform runs, such as the OpenTelemetry API or a Prometheus client, called directly from adapters and `application`. Do not wrap them in service-local interfaces.

## 9. Concurrency

- Choose the concurrency model from the work: a goroutine per request, a fixed worker pool for a queue, bounded stages for a stream or batch, one owning goroutine for state that changes in order, or workers partitioned by key for per-key order.
- Prefer stateless handlers, services and repositories. Configuration and registries are immutable after startup. Shared mutable state lives in a small type with its own mutex. Counters use `sync/atomic`.
- Every goroutine has an owner that can stop it and wait for it: `errgroup`, `sync.WaitGroup.Go` or a component's blocking `Run(ctx)`. No fire-and-forget goroutines in request paths.
- Long-running components expose `Run(ctx context.Context) error`, which blocks until ctx ends, drains and returns. The application runs them in one errgroup: the first failure cancels the others, and dependencies close after all of them have stopped.
- Only the sender closes a channel. Bound concurrency with a worker pool or a semaphore, never one goroutine per input item.
- A request's recovery does not cover goroutines it starts. A goroutine that runs request work recovers at its top and reports to its owner.
- Run `go test -race ./...` in CI.
- Replicas coordinate through the state owner's atomic operations (a conditional write, a row lock, a lease with a fencing token), never in-process locks ([technology-selection](references/technology-selection.md#guarantees-and-their-mechanisms), [postgres](references/postgres.md)). Every replica runs every job and relay, so the scheduler claims each run and a relay leases its rows ([scaling](references/scaling.md#jobs-and-schedulers)).

## 10. Data and retries

- Every effect has documented retry behavior. [idempotency](references/idempotency.md) has the decision table and the mechanism per kind of store.
- A keyed write claims its key in the same atomic unit as the work (a transaction, or one conditional write), before reading any mutable state or applying business rules, and stores its result there. A replay returns the stored result even when the state or the rules have changed since. The same key with a different request fails with `IDEMPOTENCY_KEY_REUSED`. A remote effect that cannot join the unit gets an expiring claim, the key passed on and a recorded outcome (`example/notifications`).
- Before the claim, check only what every release accepts, such as the caller, the key and the form of IDs. Those checks are contract: relax them, but never tighten them while stored keys can be replayed. Pass the business rules to the repository as a function that runs after the claim.
- Fingerprints cover every business field in a fixed order, length-prefixed, and nothing the server generates.
- A failed attempt records nothing, so the client may retry with the same key.
- One public repository method owns each atomic unit; private helpers take the open handle, and the service never sees it.
- Never hold a transaction or lock across a remote call. Persist the intent and use an outbox or a reconciled workflow.
- Bound every query by a page or batch: keyset pagination, no `OFFSET` or per-page `count(*)`, an index behind every search, exports that stream ([scaling](references/scaling.md#queries-that-stay-fast)).
- Every table has a retention rule or a stated reason to keep everything, and a claimed job deletes in batches.
- Every store and remote connection has the limits its technology offers (timeouts, pool size, retries), and startup checks that they are in force. [postgres](references/postgres.md) lists PostgreSQL's.
- A change to a schema or a stored shape works with the release that is still running: expand, migrate, then contract. Applied migrations never change. Without a schema, readers accept the old and the new shape until the old one is gone.

## 11. Tests

- Tests live in each package's `test/` folder ([testing](references/testing.md#where-tests-live)).
- Table tests for domain rules, boundaries and transitions. Every outbound port has a fake, so service tests need no database or broker.
- A test that needs real infrastructure fails without it, and `go test -short` leaves it out on purpose. A silent skip is a false green.
- Inbound adapter tests run the real thing in process: gRPC over `bufconn`, HTTP through its handler, a consumer against a real or embedded broker. Cover missing, forged and under-privileged credentials, every error mapping (code, reason, message), panic recovery and draining.
- A test lists every registered RPC and route and fails if one has no access rule.
- Outbound adapters are tested against the real technology (an embedded server, a container, or the provider's sandbox or a fake of its API), with any schema applied. Cover concurrent identical requests, a key reused for a different request, a replay after the state or the rules changed, a rejected change that must leave the key unused, cross-tenant access and the store's timeouts.
- Code that waits, such as backoff, is tested in a `testing/synctest` bubble instead of with real sleeps.
- Test observable behavior. A port with several implementations, fakes included, has one contract suite beside it that each runs.
- Drift tests check the documented routes, RPCs, permissions, subjects, fields, limits, reasons, configuration and flows against the code, and run the documented examples ([documentation](references/documentation.md#keep-the-docs-true)).
- Logs are tested too: server errors carry their text, while panic values and secrets never appear.
- A guarantee written in the docs names the test that proves it.
- A stated rate or latency target is measured under load, open loop, against the real store ([testing](references/testing.md#load-and-latency-targets)).
- [testing](references/testing.md) has the patterns, the lint configuration and the CI steps.

## 12. Checklist before delivering

Every service:

- [ ] The design matched the task's size (§1). Every technology, pattern and piece of infrastructure has a reason, and none was added without one.
- [ ] The layout and import rules hold, and depguard passes: nothing service-specific in `pkg/`, nothing generic left in `internal/`, tests in `test/` folders, one lint file at the root.
- [ ] It is correct with two or more replicas and with a full table: jobs claimed, queries bounded, retention set, no item blocking others ([scaling](references/scaling.md#questions-to-answer)).
- [ ] Entry points, state ownership, trust boundary and side effects are stated.
- [ ] Every inbound port is implemented and checked at compile time: `var _ commands.OrderCommands = (*OrderService)(nil)`.
- [ ] Inputs and work are bounded. Cancellation, startup failure, shutdown and failed exits are handled.
- [ ] Business errors have reasons. Responses and logs reveal only what they may.
- [ ] Names follow the glossary and read without comments. Published names are unchanged unless a migration was asked for. The comments that remain give a reason, a guarantee or a hazard, and none restates the code.
- [ ] The README, contracts and pages describe what the code does, changed with it, and label assumptions. Nothing unrelated changed.
- [ ] `go vet`, `golangci-lint run` (formatting included), `go test -race ./...` (drift tests included, none skipped), `govulncheck ./...` and the docs validators ran, or are reported as not run.
- [ ] The final review answers with evidence: can a teammate trace a business action from entry point to outcome, and add an implementation without rewriting unrelated code? Can a caller use the service and recover from failure from the docs alone ([documentation](references/documentation.md#the-final-review))?

Where applicable:

- [ ] **Protected operations**: identity comes from verified credentials, every method has a policy, and authorization runs on replays.
- [ ] **Network servers**: TLS or a trusted boundary, timeouts, size limits, recovery, health or readiness, draining.
- [ ] **Published contracts**: versioned, documented, regenerated and checked for breaking changes: for protobuf, `buf lint`, `buf breaking` and an RPC guide that a test checks against every RPC, field and enum value; for OpenAPI and AsyncAPI, a validator.
- [ ] **Storage**: atomic operations, bound parameters, limits in force, schema changes safe for a rolling deploy.
- [ ] **Tenant data**: scoped in lookups, writes, references, keys, caches, events and jobs.
- [ ] **Writes**: retry behavior documented and tested. Keyed operations resolve replays before checking mutable state or business rules.
- [ ] **Workers and events**: bounded concurrency, acknowledgment after durable acceptance, deduplication, recovery.
- [ ] **Remote calls**: deadlines, bounded retries, translated errors. Multi-step operations define recovery.
- [ ] **Money and measurements**: explicit units, precision, bounds, signs and rounding.
- [ ] **Stated rate or latency targets**: measured with the real binary and store, open loop, at the stated rate and above, with p99, the ceiling and its limit and the environment reported, or reported as not measured.
