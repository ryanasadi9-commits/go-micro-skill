# Go microservice rules, version 2

A rulebook for designing, building and reviewing Go microservices, packaged as a Claude Code skill, with three reference services whose code compiles and whose tests pass. It revises the original single-file "Go Microservice Template and Rulebook". The architecture, the layers and most rules are the same. The changes fix bugs in the examples, tighten the security defaults and make the rules cheaper for an assistant to load. A later revision added a design phase sized to the task, with the technologies and design patterns chosen per task within the fixed architecture ([below](#engineer-and-architect)). Another added the domain's language, code that is easy to review and extend, and documentation for every service that tests keep true ([below](#maintainability-and-service-documentation)). The latest makes services correct with several replicas and growing data, and puts what is not about one service in `pkg/` and tests in `test/` folders ([below](#replicas-growing-data-pkg-and-test-folders)).

## Install

Copy this folder into a skills directory under the name `go-microservice`:

- for one project, to `.claude/skills/go-microservice/` in the repository, and commit it;
- for every project on your machine, to `~/.claude/skills/go-microservice/`.

Claude Code loads `SKILL.md` when a task matches its description, and reads the reference files and the examples only when a task needs them. Other assistants can use the same files: point their rules file at `SKILL.md` and keep the folder together, so its links resolve. `evals/` tests the skill itself and is not needed at run time.

## Files

`SKILL.md` holds the rules every task needs: how much design a task needs, how to choose its technology and patterns, generation rules, layout, imports, naming, errors, security, logging, concurrency, data, tests and a checklist. It is 39 KB, a little over half the original's 71 KB. The detail lives in references that load only when a task needs them:

| File | Contents |
|---|---|
| `references/system-design.md` | The design phase: how deep to go, the questions, estimating, weighing alternatives, the design note, mapping a design onto the skeleton |
| `references/technology-selection.md` | Precedence, how to decide, each guarantee mapped to its mechanism per kind of store and broker, criteria per category |
| `references/design-patterns.md` | When each pattern fits and when to avoid it, its Go form and its layer, and what to avoid |
| `references/domain-language.md` | Finding the domain's terms, the glossary, operation names, vendor and legacy names |
| `references/readable-code.md` | Names a reader understands at the call site, Go conventions, short parameter lists without flags, and the few comments worth writing: why, guarantees, hazards |
| `references/maintainability.md` | A clear success path, one place per rule, when an abstraction earns its place, contract suites, small changes, where the next change goes, decision records |
| `references/documentation.md` | The pages each kind of service needs, labels for what is not implemented, drift tests, validators, what a change updates, the final review |
| `references/service-template.md` | `main`, wiring, configuration, ports, service and domain, with code |
| `references/grpc.md` | Server, access policies, error mapping, handlers, outbound clients, proto rules |
| `references/http.md` | Server, routes, middleware, JSON errors, readiness, outbound clients |
| `references/postgres.md` | Pool and limits, transactions, queries, locking, schema, row-level security, migrations |
| `references/idempotency.md` | Choosing a mechanism, keyed writes step by step, retention, acceptance tests |
| `references/scaling.md` | Running with several replicas and growing data: claimed jobs, retention, bounded queries, retries that never block, the outbox relay, consumers, the cost of a request |
| `references/service-types.md` | CRUD, ledger, consumers, gateways, integrations, reporting, workflows, stateless compute, batch |
| `references/streaming.md` | Server streams, SSE and WebSockets: backpressure, limits, resume positions, lifetime, draining, clients |
| `references/adapters.md` | What every adapter must do, and how to add one for a technology without a reference |
| `references/shared-modules.md` | The `common` and `contracts` modules, buf, versioning |
| `references/testing.md` | Test patterns, required cases, CI steps, lint configuration |
| `operations.md` | For people, not the assistant: ownership, rollout, database changes across releases, contract retirement |
| `example/` | Shared modules `common` and `contracts`, and three services: `orders` (gRPC, HTTP, PostgreSQL), `thumbnails` (stateless HTTP) and `notifications` (NATS consumer and mail provider), each with its documentation and the tests that keep it true |
| `evals/` | Thirty-one test cases for the skill, in the layout `claude plugin eval` reads |
| `scripts/check-excerpts.py` | Checks that the excerpts in the documents still match `example/` |
| `scripts/check-links.py` | Checks every relative link and anchor in the Markdown files |

## What changed from version 1

**Format**

- The rulebook is split into a core and references that load on demand. Organizational process moved to `operations.md`, because an assistant writing code cannot act on it.
- Every rule is a requirement unless it says SHOULD or MAY. Version 1 used the keywords in only two sections, so the strength of most rules was unclear.
- Code excerpts are copied from `example/`, which compiles and passes its tests, and `scripts/check-excerpts.py` checks that each one still matches its source. The few snippets from outside the example were compiled or run separately. Version 1's examples were fragments that relied on helpers they did not show, among them the identity verifier.
- Rules that a tool can check moved to tools: depguard for the layer rules, buf for the proto rules, golangci-lint for error handling and naming, and the `go.mod` `tool` directive for generator versions.

**Errors**

- Numeric code ranges (40xx for invalid input, 41xx for not found, and so on) are replaced by a `Kind` plus a published string reason, for example `ORDER_NOT_FOUND`. The status follows from the kind. Version 1 put the number at the start of the message (`4006: sku must contain 1 to 128 bytes`), so a caller had to parse it out. Now callers read the reason from `google.rpc.ErrorInfo` (gRPC) or the JSON body (HTTP).
- `errs.Error` has no `Cause` field, and its fields are unexported. Version 1's fields were exported, and only a written rule stopped code from setting `Cause` on a shared sentinel, which would race and leak one request's data into another's error. Context is now added by wrapping, with the classification first.
- FailedPrecondition maps to HTTP 400, the canonical `google.rpc` mapping, instead of 422, so it agrees with gRPC gateways and transcoders.

**Logging**

- Server-side failures are logged with their error text. Version 1 logged an error's type or status code only, which left operators nothing to debug.
- Recovered panics are logged with their stack. The panic value is logged only for runtime errors, because other values may hold request data.

**Authentication**

- Version 1 called a verify function in each handler, so a handler that forgot the call was open. Version 2 has one deny-by-default policy table, enforced by unary and stream interceptors, and a test that fails when a registered method has no policy. That includes grpc-go's own services: the health service now has three methods, `Check`, `Watch` and `List`, and each needs a rule. HTTP routes are registered from a table in which the zero policy refuses everyone.
- Version 1 installed its interceptors for unary calls only, and asked for stream equivalents in prose. Version 2 installs error mapping, recovery and authentication for streams too.
- `keyfunc`'s default starts the service even when the signing keys cannot be fetched, and then every request fails. The template fails startup instead, and a test pins the library's default.

**Lifecycle**

- Version 1's servers started in the background, reported failures on a channel, and stopped with a hard-coded 30-second budget: the same as Kubernetes' default grace period, so the kill could arrive before the forced stop and cleanup ran. Now each component has a blocking `Run(ctx)`, the application runs them in an errgroup, and dependencies close after every server has drained.
- Shutdown reports not ready, waits a drain delay so load balancers stop routing, then stops gracefully. Both budgets come from configuration, and their defaults (5 and 20 seconds) fit inside the default grace period. A second signal kills the process; version 1 swallowed it.

**Go idioms**

- `entity` and `value_object` (an underscore in a package name) merged into one `domain` package. `grpc` and `http`, which shadow the libraries, became `grpcapi` and `httpapi`. The PostgreSQL adapter, which shared the name `repository` with its port, became `postgres`.
- A missing order is `domain.ErrOrderNotFound`, not `nil, nil`. The entity uses pointer receivers throughout. Limits are constants, and the error messages are built from them.
- The binary lives in `cmd/<binary>/`, not always `cmd/api/`. Migrations follow the migration tool's naming.
- SKUs are allowlisted. Version 1 checked only their length, so a NUL byte reached PostgreSQL, which rejects it, and surfaced as an internal error.

**New material**

- An HTTP server template, and rules for outbound HTTP and gRPC clients.
- PgBouncer: it drops or rejects the startup parameters that carry the session limits, so the pool now checks at startup that the limits are in force.
- Row-level security as a backstop for tenant isolation.
- Injected ID generators and clocks, and `testing/synctest` for code that waits.
- Retention cleanup for idempotency keys.
- Lint configuration with the layer rules.

**Removed**

- The shared `lifecycle` interfaces and `observability` wrappers: `Run(ctx)`, `log/slog` and the OpenTelemetry API cover them.
- `contracts/model`, hand-written structs that mirrored the generated types.
- The numeric code constants.

## Changes after the independent review

The review rated the skill 8.5 out of 10 and asked to keep the architecture, layers and skeleton, which this revision does. Each finding was checked against the code before anything changed.

1. **PlaceOrder applied business rules before it resolved the idempotency key.** Confirmed: once a rule tightened, the replay of an accepted order failed, and the client could not learn the original outcome. Contract checks (shape and sizes) still run first; the business rules now run after the claim, only for a new key, and a replay returns the recorded outcome. The contract suite's subtest "a replay returns the recorded outcome without running the rules" and `TestReplaySurvivesATighterRule` cover it.
2. **postgres.md said one transaction sees a consistent snapshot under READ COMMITTED.** Confirmed: each statement takes its own snapshot at that level. The section now says what each isolation level guarantees and when to lock instead.
3. **depguard grouped inbound and outbound ports.** Confirmed: one `ports` rule let inbound ports import the domain. Inbound ports may now import only the standard library and outbound ports also the domain, and a 19-case import matrix was checked by planting each import.
4. **GetOrder and CancelOrder checked only for an empty order ID.** Confirmed, and wider than reported: a NUL byte or invalid UTF-8 reached PostgreSQL and came back as a 500, and the token's tenant and subject claims had no limits either. Order IDs are now allowlisted and at most 64 bytes, and claims at most 255 bytes of UTF-8 without control characters.
5. **testing.md's dependency and toolchain guidance.** Confirmed: it said the `go` line pins the toolchain and `go.sum` pins dependencies. The `go` line is a minimum and `go.sum` holds checksums. A table now says what fixes each version, and CI pins `GOTOOLCHAIN` and each tool's version.
6. **The 484-line service-template.md was required reading.** Confirmed. SKILL.md now says what each kind of task needs; service-template.md is for changes to wiring, configuration and lifecycle, and it has a contents list.
7. **Two lightweight examples.** Added `example/thumbnails`, a stateless HTTP service with no storage or outbound port, and `example/notifications`, a NATS JetStream consumer that sends email through a provider's API with retries, dead letters and deduplication, and no network server. service-types.md describes both, with checked excerpts.
8. **Evals.** Added nine cases: a stateless service, inventory, a consumer, a payment integration, a scheduled job, streaming, a change to an existing repository, a review, and a worker on a stack the examples do not use (SQS and DynamoDB). Each states the expected decisions and has 7 to 10 graders. They have not been run.
9. **Streaming guidance.** Added `references/streaming.md`.

Found while making these changes:

- `streamErrors` reported a client that left mid-stream as Internal and logged it at Error. It is now Canceled, logged at Info.
- Streams that the drain ended logged at Error. They now end with `SERVER_DRAINING`, logged at Info.
- The public health `Watch` stream held every graceful drain until the shutdown timeout, because `GracefulStop` waits for streams and a `Send` blocked on flow control ignores context cancellation. A `streamDrain` interceptor now ends every stream when the drain starts.
- `MaxConcurrentStreams` was grpc-go's default, unlimited, although `Watch` is public. It is now 100 per connection, and `MaxConnectionAge` (30 minutes, with 15 seconds of grace) moves long-lived clients to new replicas.
- A ResourceExhausted kind, for rate limits and quotas: gRPC ResourceExhausted, HTTP 429.

## Adapter choice and scope

An earlier revision made the adapters a choice: SKILL.md §1 had the assistant choose one for each entry point, store and remote dependency, and `references/adapters.md` listed what every adapter must do and how to add one. The next section takes that further.

## Engineer and architect

This revision keeps the skeleton, the layers, ports and adapters, the dependency direction and the separation of concerns. It changes what the assistant decides within them: the design, each technology and each pattern.

- **Design, sized to the task.** SKILL.md §1 opens with a table. A review or a small change reads the code and follows it. A new use case, endpoint, consumer or adapter gets a design paragraph. A new service, a new store, broker or protocol, a flow across services, a stated scale, latency or availability target, or an effect that cannot be undone gets a design note before any code. `references/system-design.md` has the questions (requirements, boundaries, data ownership, load, scalability and availability, consistency and durability, synchronous or asynchronous, storage and caching, coordination, failures, security, cost, alternatives), estimation with worked numbers, a note template, where each part of a design lands in the code, and `example/notifications` written up as a design note.
- **Technology, chosen per task.** The precedence is the user's request, then what the project and platform run, then the guarantees the requirements need, then operating cost and simplicity, which favor the fewest new moving parts. The examples' technologies illustrate the skeleton and never break a tie. `references/technology-selection.md` maps each guarantee the rules protect (one effect per intent, an atomic change, refusing stale updates, order, durability, expiry and leases, freshness) to the mechanism that provides it in relational, document, key-value, wide-column and search stores, brokers and object storage. It gives criteria for storage, protocols, brokers, caches, authentication, formats, libraries, observability, coordination and runtimes, including serverless and no infrastructure at all.
- **Patterns, chosen per problem.** `references/design-patterns.md` says when each pattern fits, when to avoid it, its Go form and where it sits in the layers: Strategy, Factory, Builder, State, Specification, Decorator, Observer, Pipeline, retry with backoff, circuit breaker, bulkhead, idempotent consumer, outbox, saga, CQRS, event sourcing, anti-corruption layer and unit of work, plus what to avoid. Its three new code snippets were compiled and tested.
- **Technology moved out of the universal core.** In SKILL.md, rule 5 binds every query, command, key or URL, not only SQL, and shared invariants use the state owner's own mechanism. The layout shows slots (`<transport>/`, `<technology>/`, `<capability>/`) and allows new outbound port categories such as `cache` or `blobstore`. Every inbound adapter maps the error kinds, with gRPC and HTTP as the reference mapping. The order of time limits, shutdown, logging, metrics and the tests are stated for any technology, with PostgreSQL as an example. `pgx.Tx`, the PostgreSQL session timeouts and SQL migrations now live in `references/postgres.md`, which opens with a table of how PostgreSQL meets each general rule. `references/idempotency.md` states the keyed-write guarantee for any store, with the mechanism per kind of store. `references/testing.md` separates the requirements from the examples' recipes. Each reference says when to load it.
- **Configuration.** `thumbnails` and `notifications` no longer enable protogetter, because they use no protobuf. In `orders`, a comment says that its pgx entry in depguard stands for the driver of each store or remote service a service uses.
- **Contradictions resolved.** "Deny by default" now asks for an access table for RPCs and routes, while a consumer states its trust boundary, as `notifications` does. The layout's example package `mongodb/` avoids shadowing the driver's `mongo` package. One gift-card grader accepted only two of the valid designs for overlapping runs.
- **Evals.** Seven new cases (below), and deterministic graders added to the existing ones: the skeleton's packages in the files created, the requested drivers in `go.mod`, the absence of unrequested infrastructure, no restructuring of an existing repository, tests actually run, and an indicator that the skill was loaded.

SKILL.md grew from 25 KB to 29 KB, for the sizing table and the rules on technology and patterns. The three new references (42 KB) load only for design, technology or pattern work.

The skill now designs the service it builds, and the boundaries around it when a task asks. It still fixes one architecture: vertical slices or a different layering stay out of scope, by design. CQRS, event sourcing and sagas are patterns used inside it when a requirement calls for them. Only some technologies have tested examples: gRPC, HTTP, PostgreSQL, NATS JetStream (consumer and key-value store) and an HTTP vendor client. For anything else the skill gives the guarantees and the mechanisms to verify, and the assistant must say what it did not test against the real technology.

## Maintainability and service documentation

This revision keeps the skeleton, the layers, the import direction, the design workflow and the free choice of technology and patterns. It adds what makes the code easy for a new teammate to understand, change safely and operate, and has every service ship documentation written from its code.

- **Domain language.** Rule 9 asks for one term per concept in code, contracts, docs and tests, and for operations named for what the business does (`CancelOrder`, not `DeleteOrder`). It keeps published names (wire names, field numbers, subjects, database identifiers, reasons, shared Go APIs) unless a compatible migration is requested, and translates a vendor's terms in its adapter. `references/domain-language.md` covers finding the terms, the glossary, vendor and legacy names, Go names and comments. Each example has a glossary: `orders` in `docs/domain.md`, and `thumbnails` and `notifications` in their READMEs. Applying it caught one stray term: the proto called an order item a "line".
- **Comments.** Version 2 said exported identifiers SHOULD be documented, and its lint configurations hid comment findings with the `comments` exclusion preset. Rule 10 now requires a comment on every package and exported declaration of new or changed hand-written code, saying what the signature cannot say, and leaves generated code to its generator. revive's `package-comments` and `exported` rules enforce it in each service and in `common`, which has a lint configuration for the first time; buf's `COMMENTS` rule does the same for the proto. All the examples pass.
- **Maintainability.** `references/maintainability.md` covers a clear success path, one place per rule, when an abstraction earns its place, contract suites, small reviewable changes and decision records. Each port with several implementations has one contract suite that every implementation runs, fakes included: `repositorytest` in both services that store data, and `clienttest` for the mail provider in `notifications`. Each service's maintenance page works through one future change and the packages it touches: marking an order paid, sending some tenants' mail through a second provider, and adding an image format.
- **Documentation.** `references/documentation.md` lists the pages each kind of service needs, and SKILL.md rules 12 and 13 make them part of every change. `orders` has a README, `docs/domain.md`, `api.md` (HTTP usage and an RPC guide), `flows.md`, `operations.md`, `maintenance.md`, two ADRs, `api/openapi.yaml` and a commented proto. `notifications` has a README, `docs/design.md`, `events.md`, `flows.md`, `operations.md`, `maintenance.md`, an ADR and `api/asyncapi.yaml`, and no OpenAPI, because it serves no HTTP. `thumbnails` keeps every page as a section of its README, beside `api/openapi.yaml`. The pages label assumptions, limitations and proposals, and invent nothing.
- **Docs that tests keep true.** 44 drift tests compare the pages and contracts with the code: routes, methods, permissions, RPCs, subjects, fields, headers, limits, reasons and their statuses, configuration, flows, lifecycles and the data diagram. They also replay the documented examples against the real handler or an embedded broker. A new package, `common/doccheck`, reads the Markdown and YAML for them, and a depguard rule keeps it and the contract suites out of production code. Redocly CLI, the AsyncAPI CLI, buf, mermaid-cli and `scripts/check-links.py` check what tools can.
- **Delivery.** The checklist adds names, comments, docs and validators. It ends with three questions to answer with evidence: can a teammate trace a business action from its entry point to its outcome, can they add an implementation without rewriting unrelated code, and can a caller use the service and recover from failure using the docs alone?
- **Evals.** Six new cases (below): inconsistent terminology, a legacy wire name, an updated limit and error message, a small change with tempting unrelated fixes, a second provider and a worker without an HTTP API. `inventory-reservations` and `consumer-loyalty-points` now also grade the documentation and the final review.

SKILL.md grew from 29 KB to 33 KB. The three new references (36 KB) load only for naming, review or extension work, or documentation.

## Transports, published names and delivery guarantees

This revision answers a third review. The skeleton, the layers, the design workflow and the documentation structure are unchanged.

- **Use cases are bound to transports, not derived from them.** The drift tests used to require an HTTP operation named after every use case (`TestOperationsAreTheUseCases`), which contradicted the gRPC-only `MarkOrderPaid` that `orders/docs/maintenance.md` describes. `TestRoutesInvokeTheirUseCases` and `TestRPCsInvokeTheirUseCases` now call every route and RPC the adapters register with a recording fake, name the use case that ran (`doccheck.UseCaseOf`) and compare it with the use-case table (`doccheck.Bindings`, `doccheck.CompareBindings`). A use case needs one entry point of any kind: a route, an RPC, an event, or several. `TestUseCaseTableMatchesTheContracts` checks the table against the inbound port and the contracts.
- **Legacy published names.** A cell of the use-case table may bind several names, so a deprecated `VoidOrder` RPC or `POST /v1/orders/{id}/void` route can invoke `CancelOrder` while the code keeps the domain's word. `orders/docs/domain.md` § Published names, `orders/docs/maintenance.md` and `references/domain-language.md` give the steps, and the glossary lists every published name of a term.
- **Doc checks that read structure.** `doccheck.Flow` checks the diagrams of each flow section: they name the section's use case, every route they show is bound to it or is a call the code makes for it (such as the mail provider's), and every UPPER_SNAKE name is a reason the code returns or a setting. `TestGlossaryMatchesTheCode` holds the numbers in a glossary row that names a limit's constant to that constant, and `doccheck.GoFiles` fails on a Go file that a page names and the module lacks. The checks read code spans, tables and diagrams, never sentences.
- **Notification guarantees.** A send whose outcome was lost used to be repeated with the same idempotency key for as long as retries lasted, so a repeat after the provider's 24-hour window, or through another provider, could send a second email. The delivery record now keeps the first send's provider and start time (`<tenant>.<event>.first` in NATS KV, outliving releases). A repeat to another provider, or later than the window less `MAIL_TIMEOUT` and a minute of clock skew, is dead-lettered as `OUTCOME_UNKNOWN` instead of sent. A message past its last attempt is dead-lettered as `ATTEMPTS_EXHAUSTED` without a send, and a failed dead-letter publish is retried with backoff, again without a send. `events.md`, `design.md` and `operations.md` state the guarantee as it is: at most one email per notification under named conditions, and not at least once, because an uncertain outcome waits for a person, with recovery steps.
- **Panic logs.** The consumer logs a panic's type and stack, and its message only for a `runtime.Error`. It never logs the value, which may hold request data. A test panics with synthetic addresses and parameters as a string, an error, a struct, a pointer and a runtime error.
- **Technology choice, one rule.** Some pages called the examples' stack illustrative while others made it the fallback when nothing else decided. SKILL.md (§1 and rule 8), `references/technology-selection.md` and this README now say the same: the user's request, then what the project and platform run, then the guarantees the requirements need, then operating cost and simplicity, which favor the fewest new moving parts. The examples' technologies never break a tie.
- **Evals.** Five new cases: an RPC-only use case and a legacy alias against a drift test that derives names, a docs review with planted drift beside legitimate differences, duplicate receipts after a long provider outage, panic values in logs, and a technology choice from a platform that runs none of the examples' stores.

## Readable code, and documentation in proportion

This revision comes from reading a service that a user built with the previous version from a plain description of what it should do. The code was sound and its tests passed, but it showed where the rules themselves pushed in the wrong direction. Every change below is general: none is specific to that service's domain.

- **Comments.** Rule 10 required a comment on every package and exported declaration, and lint enforced it with revive's `exported` and `package-comments` rules and staticcheck's ST1000. The result was comments that restate the code, about one line in six, such as `// ID returns the merchant's ID.` and `// UpdateTerminal implements repository.TerminalRepository.`. When the user then asked for the comments to go, the useful ones went too: which lock covers which rows, why a stored value must never be renamed. Rule 10 now asks for code that explains itself. A comment is written only for a reason, a guarantee callers rely on, or a hazard, and never restates a name. Pruning sorts the comments before deleting them: what they knew moves into a name, a type, a constant or a test, or stays as a comment. Published contracts stay fully documented (`buf lint` with `COMMENTS` is unchanged), because their readers never see the Go code. The next revision changed this for protobuf.
- **Names and parameters.** The new `references/readable-code.md` holds the naming rules from `domain-language.md` and adds what the code showed: names read at the call site (`rules, found :=`, not `found.Found`), one meaning per short name in a file, no boolean flag parameters (`CheckNote(note, true)`), at most five parameters, structs for values of one type that a caller could swap, named constants for numbers like `[:22]`, and one verb per kind of check (`Valid…` returns a bool, `Check…` an error, `Parse…` a value and an error). SKILL.md §5 and its checklist say the same in short.
- **Lint.** revive keeps `exported` for its stutter check only and drops `package-comments`. It adds `flag-parameter`, `argument-limit` (5), `confusing-naming` and `redefines-builtin-id`. staticcheck runs everything except ST1000, so a comment that does exist must still start with its name (ST1020 to ST1022).
- **The examples follow the rules they teach.** 255 comments that restated code were deleted from the four modules, and 87 were rewritten to give their reason in fewer words. Comment lines fell from 1,031 to 776, about one for every eight lines of code; most of the rest are in `notifications`, whose delivery guarantees no name can carry. The new lint rules found eight things to fix: `logFailure` and a test helper with six parameters now take structs, a `pk bool` became a named field, and `load`, `goFiles`, `names` and `claim` no longer differ from an exported name only in case. Names that a comment had stood in for were renamed, such as `messageIDByKey` instead of `sent // idempotency key → message ID`. `NewOrder` and `RestoreOrder` took the tenant and customer as two of three strings in a row, the exact mistake the new reference warns against, and now take a `domain.Owner`. `NewNotification`, with four strings in a row, became `Notification.Check`, and `doccheck.Flow` takes a `FlowPage` instead of six parameters.
- **Flows in proportion.** The skill asked for a sequence diagram and steps for every use case, and a drift test required one, so plain reads got full diagrams too. Now each use case still has a section, but a diagram is drawn where there is something to show: a write and its atomic boundary, a call to another service, an asynchronous step, a change of state. A read on the common path gets a few sentences, as `GetOrder` does in `orders/docs/flows.md`. The drift test still requires a diagram for every write.
- **A design note that stays short.** Telling the note to record every departure from the design made it grow into a log, with tables of numbered questions and a list of decisions made while building. `references/system-design.md` now says to rewrite the part of the note that changed, give a significant change of direction an ADR, move answered questions into the text, and put detail that outgrows a line on its own page. `references/documentation.md` adds that each fact lives on one page and the docs grow with what a service does differently, not with its number of operations. SKILL.md rule 12 says both in a sentence.
- **Evals.** A new case, `readable-code-cleanup`, asks for a cleanup of a small package with restating comments, flag parameters, six parameters, vague names, magic numbers and commented-out code. It also holds two comments that matter and must survive in some form. `naming-inconsistent-terms` no longer requires doc comments on the renamed declarations: it requires that none restates a name.

## Protobuf contracts without comments

The user asked for proto files without comments, with names and docs enough to understand the API. A service built with the previous revision had 397 comment lines in an 835-line proto, most of them restating a name, because buf's `COMMENTS` lint rule required a comment on every element.

- **The rule.** A `.proto` has no comments. Names carry the meaning, with the unit in a field's name where it has one (`amount_minor`, `ttl_seconds`). What a name cannot say goes in the RPC guide of the service's API page: each RPC's permission, retry behavior and errors; each field's meaning, units, bounds and presence; each enum value's meaning, and what a client does with one it does not know. A field name means the same in every message, so the guide describes it once. SKILL.md rule 10 and its checklist, `readable-code.md`, `grpc.md`, `documentation.md`, `shared-modules.md` and `testing.md` say so. OpenAPI and AsyncAPI keep their descriptions, which renderers show to callers.
- **Drift tests instead of a lint rule.** buf no longer runs `COMMENTS`. Two new tests in `orders`, `TestRPCGuideDescribesEveryField` and `TestOrderStatusesTableMatchesTheContract`, read the generated descriptors and fail when a field or an enum value has no row in `docs/api.md`, or a row names something the contract lacks. With `TestRPCGuideMatchesTheService`, the guide cannot fall behind the contract.
- **The example.** `common.proto` and `orders.proto` lost every comment; their names already said what each element is. Where a comment held something the docs lacked, it moved first: a field table and an order-status table in `orders/docs/api.md`, and the fact that a response's request ID is empty when the request's was not valid. The regenerated code differs only in its doc comments, and `buf breaking` finds nothing.
- **Existing repositories.** A repository whose protos have comments keeps them until someone asks for them to go. Then they are sorted first, as for Go code: what they know that a name cannot say moves to the guide, and published names stay even when a comment shows a name is unclear (`amount` in minor units stays `amount`; a better name is a migration for the next version).
- **Evals.** A new case, `proto-comments-to-docs`, asks for the comments to be removed from a payouts contract whose comments hold minor units, a currency allowlist, the meaning of each status, presence rules and a deprecated field kept for old app versions. It checks that the protos have no comments, buf no longer requires them, every fact reached the API page and no published name or number changed. `inventory-reservations` now expects a proto without comments and an RPC guide that covers it.

## Measured targets and database outages

The user asked whether a service built with the previous revision could serve high request rates within 20 ms. Answering meant a load test of that service. It turned up four things the skill should say for every service.

- **Targets are measured.** The skill asked a design to state its targets but never said how to check them. `testing.md` has a new section, [load and latency targets](references/testing.md#load-and-latency-targets): run the real binary, store and credentials, open loop, with each request timed from its scheduled start; run at the stated rate and above it to find the ceiling; report p50, p99, p99.9 and max with the achieved rate, the errors and the environment; name what limits the ceiling; run reads and writes together, and outages under load. SKILL.md §11 and its checklist point to it. `system-design.md` asks the note to say how each target will be measured and what the hot path's ceiling is.
- **A database that is down is Unavailable.** The example's `classify` relied on `pgconn.SafeToRetry`, which covers a statement that never reached the server but not a connection that could not be made. With PostgreSQL stopped, every request failed as Internal, although `docs/api.md` and the runbook promised `UNAVAILABLE`. `classify` now also maps `*pgconn.ConnectError`, too many connections (`53300`), and the codes a server sends while it shuts down, crashes or starts (`57P01` to `57P03`), as in a failover. A failed password stays internal, because a retry will not fix it. Two new tests that need no database check this.
- **Pool size.** pgx's default pool is the number of CPUs, at least 4. The load test reached it: reads by ID peaked at about 5,500 per second with 4 connections, and 7,100 with 16, on the same machine. `postgres.md` now says to size `MaxConns` from the peak rate and the time a connection is held, keep all replicas' pools under the database's `max_connections`, and keep the default when no load is stated.
- **A row that every write updates.** A global revision counter capped writes at about 1,400 per second, whatever the number of replicas, because each write holds its lock until it commits. `postgres.md` says to lock such a row last in the transaction and to measure its ceiling when the design depends on one.
- **Evals.** `design-ticket-scanning` has a new grader: the design says how its 300 ms target will be verified, or that it is not yet measured.

## Replicas, growing data, pkg and test folders

A code review of three services built with the previous revision found the structure and discipline strong and the services not ready for load. Much of what it found came from the skill and its examples: no rule about a second replica, an idempotency table the example never pruned, database tests that skipped quietly, a lint file copied per service, and server code each service would copy. The user also asked for generic code in a `pkg/` folder beside `cmd` and `internal`, and for tests in folders of their own.

| Found | The skill now says | The examples now |
|---|---|---|
| A job runs on every replica | The scheduler claims each run, so no job can forget | `orders/pkg/jobs` with a PostgreSQL claimer, tested with two schedulers |
| Tables grow without limit | Every table has retention, deleted in batches | A claimed job prunes idempotency keys |
| One failing item delays all the others | Back off and count per item, then set it aside; an outage is not the item's fault | A consumer test shows a failing message does not hold back the next |
| Queries grow with a tenant's data | Keyset pages, no `OFFSET` or per-page count, batches in events and jobs | |
| Every request pays several store calls; one global guard rejects all tenants | Cache with a stated staleness; readiness only for what every request needs; scope guards per tenant | |
| A large shared module that owns the services | Small opt-in packages; code moves to `common` on its second user | `common/httpserver` and `common/panics`, each optional |
| Lint and shared code copied per service | One `.golangci.yml` at the root, and a test per service that its rules name it | `doccheck.LintCoversService`; lll, nestif and gocognit added |
| Database tests skip and the build is green | They fail without a database; `-short` leaves them out openly | `orders/pkg/pgtest` |
| Docs that pass their checks and are false | A guarantee names the test that proves it, and the named test must exist | `doccheck.TestNames` |
| Private metaphors, nested closures, long lines | The field's words, flat wiring, one retry rule per loop, 120 columns | |

- **pkg/.** What would work unchanged in another service is in `pkg/<capability>/`, imports nothing of the service, and is translated to the port's words by a thin adapter: `orders/pkg/{auth,grpcserver,pgdb,idempotency,jobs,jsonbody,pgtest}`, `thumbnails/pkg/{imaging,upload}`, `notifications/pkg/{jetconsumer,mailapi,natsconn,natstest}`.
- **test/.** Every package's tests are in a `test/` folder beside it, in package `<name>_test`, so they use what the package exports. Constructors take clocks and limits, so no test reaches into a private field.
- **The outbox.** `scaling.md` gives its SQL, which was run by hand against PostgreSQL 16. No example has an outbox, so no test keeps that SQL true.
- **Checks in this revision.** All five modules are gofmt-clean and tidy, and pass vet, `golangci-lint run` with the one root configuration and `go test -race` against PostgreSQL 16, with no test skipped. `buf lint` passes, and the OpenAPI, AsyncAPI and Mermaid sources validate. 49 planted mistakes, among them an unclaimed job, a claim that ignores its period, retention that deletes new rows, a consumer that retries in place and a service missing from the lint rules, were each caught, and every file was restored byte for byte. The first run missed the retry in place, so that test was tightened. The 11 variants of `orders` behave as intended. Nine planted forbidden imports were reported by depguard. All 31 eval cases load in `claude plugin eval` with a cost ceiling of zero; they have not been run.
- **Evals.** `scale-out-to-three-replicas` gives a small service with an unclaimed job, a relay that one bad event stalls and an `OFFSET` listing. `external-api-client-layout` asks for a service that calls a provider, and checks `pkg/`, the adapter and the `test/` folders.

## How this was verified

The examples were built and tested with Go 1.27.5 (their modules declare `go 1.26.0`), grpc-go 1.86.0, pgx 5.13.0, golang-jwt 5.4.0, keyfunc 3.9.2, protobuf 1.36.12, protoc-gen-go-grpc 1.6.2, nats.go 1.56.0, nats-server 2.15.3, buf 1.76.0, golangci-lint 2.16.0 and PostgreSQL 16.15.

- Every file is gofmt-formatted and `go mod tidy -diff` reports nothing. `go build` and `go vet` pass in all five modules, and `go test -race` passes in all but `contracts`, which holds only generated code.
- `orders` has 11 integration tests against PostgreSQL. The concurrent, replay, rejected-change and unfinished-claim tests among them passed 30 runs in a row.
- `notifications` is tested against an embedded NATS server: claims that expire, records that outlive them, retries, dead letters, panics, shutdown with a message in hand, the worker bound, losing the broker, and an end-to-end run with a fake provider that fails first. Control experiments broke each guarantee in turn (for example, ignoring the record, or ending a message without its dead-letter copy), and a test failed every time.
- `thumbnails` is tested with decompression bombs, truncated and unsupported images and EXIF stripping. Control experiments showed the tests fail when the size check moves after decoding, or when a free slot waits.
- `golangci-lint run` reports no issues in the three services. Each depguard layer rule and each forbidden call was checked by planting a violation and confirming the report.
- `buf lint` passes, and `buf generate` reproduces the committed `gen/` exactly.
- The SQL snippets that are not part of the example were run against PostgreSQL 16: the row-level security policy and the role check that goes with it, the role-level limits, and the retention cleanup, including that cleanup skips an uncommitted claim.
- The Go snippets that are not part of the example compile, vet clean and pass the same lint configuration.
- The code in `references/streaming.md` was compiled and tested in a scratch copy of the example that implements the stream; that copy is not shipped. The behaviors the text relies on were measured there: `Send` blocks after 12 events of 16 KiB to a reader that stopped, a blocked `Send` ignores context cancellation, and `net/http`'s `WriteTimeout` cut an event stream after 4 events unless each write set its own deadline.
- `scripts/check-excerpts.py` confirms that each of the 51 excerpts headed by an `example/...` path appears in that file. Planted drift showed that it reports a changed line, a missing file and chunks out of order, and in this revision it caught an excerpt of the orders lint configuration that a new comment had made stale. All 155 relative links and their anchors resolve; planted broken links and anchors were reported.

Checked again for the engineer-and-architect revision:

- All five modules: gofmt, `go mod tidy -diff`, `go build` and `go vet` clean, `go test -race` passing (`orders` without PostgreSQL this time, so its storage tests skipped; no code in `orders` changed). `golangci-lint run` reports no issues in the three services after the configuration changes, and seven planted imports across them (a non-standard import in a domain, a driver in a service and in an outbound port, `configs` in a service, pgx in an inbound adapter) were each reported by depguard.
- The Specification, Decorator and Pipeline snippets in `references/design-patterns.md` were compiled in a scratch module and passed `go vet` and 20 runs of `go test -race`: tenant separation, expiry, uncached errors, the size bound and eviction on save for the cache, and an error in each stage of the pipeline, a parent cancellation and no leaked goroutines. golangci-lint reports nothing in the snippet code.
- The repository for `existing-repo-redis-rate-limit` builds, vets and passes its tests with `-race`.
- Every eval case loads in `claude plugin eval` (Claude Code 2.1.346) with a cost ceiling of zero, which validates the prompts, the case files and the graders without running a model; a planted invalid grader was rejected. The regular expressions of the deterministic graders were tested in Node, which uses the same engine, against file lists that should and should not match.

Not run: `govulncheck` (the build environment could not reach the vulnerability database), `buf breaking` (the example has no release history to compare against), the PostgreSQL integration tests in this revision (no server; no code they cover changed), and the evals themselves (each run is a billed model run; see below).

Checked again for this revision, with the same toolchain plus Redocly CLI 2.91.0, AsyncAPI CLI 3.6.0 (parser 3.6.6) and mermaid-cli 11.17.1:

- All five modules: gofmt, `go mod tidy -diff`, `go build` and `go vet` clean, and `go test -race` passing. `orders` ran against PostgreSQL 16 and no test skipped: the repository's contract suite and the adapter's timeout, schema and retry tests all passed. `golangci-lint run` reports no issues in `common` or the three services, with revive's comment rules on.
- `buf lint` passes with `COMMENTS`. `buf breaking` against the previous revision finds no breaking change, since the only proto change is a comment. `buf generate` reproduces `gen/`.
- Both OpenAPI documents pass `redocly lint`, each with two accepted problems that its ignore file explains. The AsyncAPI 3.1.0 document is valid in the CLI, with no governance issues, and in the parser.
- All 12 Mermaid diagrams on 5 pages render, all 334 relative links and anchors resolve, and all 59 excerpts match their source.
- The 44 drift tests pass. Planted mistakes tested the checks. Each file was changed, its check was run and the file was restored, and a byte comparison confirmed every restore. All 23 were caught:

| Planted mistake | Caught by |
|---|---|
| A route renamed in code (`orders`, `thumbnails`) | `TestRoutesMatchTheOpenAPIContract`: `route POST /v1/orders/{id}/void is not in api/openapi.yaml` |
| A flow removed (`orders`, `notifications`) | `TestEveryUseCaseHasAFlow`: `docs/flows.md has no section "CancelOrder" for the use case` |
| An outdated HTTP example, and an outdated dead-letter example | `TestDocumentedHTTPExamples`, and `TestDocumentedExamplesRunEndToEnd` against an embedded NATS server |
| An adapter imported into a service (`orders`, `notifications`) | depguard: `import ... is not allowed from list 'service'` |
| A boolean flag parameter; a function with six parameters; two names that differ only in case; a doc comment that does not start with its name | revive `flag-parameter`, `argument-limit` and `confusing-naming`; staticcheck ST1020 |
| A reason in code missing from the docs; a limit changed in code only; a setting nobody documented | `TestReasonsAreDocumented`, `TestLimitsAreDocumented`, `TestConfigurationTableMatchesTheCode` |
| A column without the data diagram; an RPC renamed in the guide; a wrong status in the reasons table | `TestDataDiagramMatchesTheSchema`, `TestRPCGuideMatchesTheService`, `TestReasonsTableMatchesTheStatusCodes` |
| An AsyncAPI field renamed; an invalid AsyncAPI document | `TestEventMatchesTheContract`; `asyncapi validate` |
| A proto field without a comment; a proto changed without regenerating | `buf lint`; `buf generate` and a diff of `gen/` |
| An OpenAPI example that breaks its schema | `redocly lint` (`no-invalid-media-type-examples`) |
| A heading renamed under a link; code changed under a quoted excerpt; a diagram that does not parse | `check-links.py`, `check-excerpts.py`, mermaid-cli |

- The six new eval repositories are gofmt-clean and tidy, and pass vet and their tests. The receipts repository also passes its lint configuration. The suspender worker was also run in a scratch copy, not shipped, against an embedded NATS server: a suspension, a missing account, an outage retried and then dead-lettered, an event not yet due, and a malformed event. Each ended as the case's expected outcome describes, so the graders compare the docs with real behavior. In the update-limit repository, a planted code-only change of the limit failed its drift test.
- All 22 cases load in `claude plugin eval` with a cost ceiling of zero, scaffolds and tools granted. The 37 new regular-expression graders were tested in Node against three inputs. The untouched scaffold should fail the graders that check for a change. A simulated good result should pass every grader. A planted mistake per grader should fail it. All of them behaved as expected, and so did two variants that should pass: provider variables named after the region, and a local `node_modules` holding OpenAPI files.

Not run in this revision: `govulncheck`, because this environment's network policy blocks `vuln.go.dev`, and the evals themselves, because each run is a billed model run.

Checked again for the revision on transports, published names and delivery guarantees, with the same tools:

- All five modules: gofmt, `go mod tidy -diff` and `go vet` clean, `go test -race` passing (`orders` against PostgreSQL 16) and `golangci-lint run` reporting no issues. `buf lint` passes, `buf breaking` against the previous revision finds nothing, and `buf generate` reproduces `gen/`. Both OpenAPI documents pass `redocly lint` with the same two accepted warnings. The AsyncAPI document, with its two new dead-letter reasons, is valid in the CLI and the parser. The 5 pages with Mermaid diagrams render, all 350 relative links and anchors resolve, and all 59 excerpts match their source.
- 13 new planted mistakes; all 36 were caught and every file was restored byte for byte. Seven of the documentation mistakes apply to the previous revision as well, and its checks missed all seven:

| Planted mistake | Caught by |
|---|---|
| A diagram showing a route the code does not serve (`orders`, `thumbnails`), or a provider route the client does not call (`notifications`) | `TestFlowsShowTheirOwnUseCase`: `docs/flows.md § CancelOrder shows POST /v1/orders/{id}/void, which is not a route that CancelOrder is served by or calls` |
| A reason in a diagram that the code does not return | `TestFlowsShowTheirOwnUseCase`: `shows OUTCOME_UNCERTAIN, which is neither a reason the code returns nor a setting` |
| GetOrder's flow under the CancelOrder heading | `TestEveryUseCaseHasAFlow`: `docs/flows.md § CancelOrder has no diagram, which a write needs` (before flows became proportional, `TestFlowsShowTheirOwnUseCase`: `no diagram names CancelOrder`) |
| An outdated limit in the glossary | `TestGlossaryMatchesTheCode`: `Quantity says 1000, which no constant the row names holds` |
| A test file that the docs name and the module lacks (`orders`, `notifications`) | `TestNamedGoFilesExist`: `docs/domain.md names service/orders_test.go, which is not a file of the module` |
| A repeat after the provider's window; a repeat through another provider | `TestLostResponseIsNotResentAfterTheWindow`; `TestProviderChangeIsNotResent` |
| The first send forgotten when a claim is released | the NATS KV contract suite: `the first send outlasts releases and leases` |
| A send after the last attempt | `TestFailedDeadLetterIsCopiedAgainWithoutSending` |
| The panic value logged | `TestPanicValuesStayOutOfTheLogs`: `a panic value reached the logs` |

- Variants of `orders`, built in scratch copies of `common`, `contracts` and `orders` and not shipped, show which alternatives pass and which inconsistencies fail:

| Variant | Result |
|---|---|
| A deprecated `VoidOrder` RPC and `POST /v1/orders/{id}/void`, both calling `CancelOrder`, with the contracts and docs updated | passes `buf lint`, `buf generate`, `go vet` and the tests |
| `MarkOrderPaid` over gRPC only, built by following the worked example in `orders/docs/maintenance.md` | passes |
| Both at once | passes |
| The legacy RPC, or the legacy route, wired to `GetOrder` | fails: `gRPC VoidOrder invokes GetOrder, but the use-case table binds it to CancelOrder`; the route fails on its idempotency key first |
| The legacy names missing from the table; the table binding an RPC that the contract lacks; the legacy name made a use case of its own | fails, naming the RPC and its binding |
| `MarkOrderPaid` without a table row; a use case with no entry point | fails: `the use-case table does not bind it`; `MarkOrderPaid has no entry point` |

  The previous revision's tests rejected all three valid variants: `RPC VoidOrder is not a use case of commands.OrderCommands: name them alike`, and `use case MarkOrderPaid has no operation "markOrderPaid" in api/openapi.yaml`.
- The four new eval repositories with Go code are gofmt-clean and pass vet (the fifth case starts from `platform.md` alone). Their tests pass, except the drift test of `transport-bindings-legacy-alias`, which fails as its prompt says. For three cases a reference solution was written in scratch: it passes, and its new tests fail on the drift, the wrong binding or the old logging they guard against.
- All 27 cases load in `claude plugin eval` with a cost ceiling of zero. The 20 new regular-expression graders were tested in Node against the scaffold, a good result (the reference solution where there is one), 33 planted mistakes and 10 variants that should pass, such as comments that name `MarkOrderPaid`, a table with a business-action column first, and four spellings of an uncertain-outcome reason. All behaved as expected.
- `TestMethodWithoutPolicyIsDenied` in `orders` failed now and then: the server can end a denied stream before the client's `Send` returns, which then reports `io.EOF`. The test accepts that. It passed 15 consecutive runs with `-race`.

Not run in this revision: `govulncheck`, because the network policy blocks `vuln.go.dev`; the provider's real 24-hour window, which the tests replace with a fake clock and a fake provider; and the evals themselves, because each run is a billed model run.

## Running the examples

```bash
cd example/orders && go test -race ./...
```

`thumbnails` needs nothing else, and `notifications` starts its own NATS server inside the tests:

```bash
cd example/thumbnails && go test -race ./...
```

```bash
cd example/notifications && go test -race ./...
```

The PostgreSQL tests need `DB_TEST_URL` to name a database they may write to, and fail without it; `go test -short` leaves them out. Each test creates and drops its own schema. For example, with a local server:

```bash
cd example/orders && DB_TEST_URL='postgres://user:password@localhost:5432/orders_test' go test -race ./...
```

To lint, use a golangci-lint 2.x built with Go 1.26 or newer (2.16.0 was used here); a build made with an older Go refuses the module. One configuration at `example/.golangci.yml` covers every module; run it in each:

```bash
cd example/orders && golangci-lint run
```

The modules are named `github.com/yourorg/...` and are not published. The services reach `common` and `contracts` through `replace` directives, which a real service would not have.

After changing the example or an excerpt, check that they still agree, and that every link and anchor resolves (Python 3, standard library only):

```bash
python3 scripts/check-excerpts.py
```

```bash
python3 scripts/check-links.py .
```
Checked again for the revision on readable code, with the same tools:

- The four modules with hand-written Go code: gofmt and `go vet` clean, `golangci-lint run` reporting no issues with the new readability rules, and `go test -race` passing, `orders` against PostgreSQL 16. Both OpenAPI documents pass `redocly lint`, the AsyncAPI document is valid in the CLI and the parser, `buf lint` passes, the 3 changed pages with Mermaid diagrams render, all 365 relative links and anchors resolve, and all 59 excerpts match their source, after 29 of their chunks were regenerated from the pruned code.
- The planted mistakes: the one for an exported function without a comment was removed, because such a function is now allowed. Four were added for the readability rules. All 39 were caught, and every file was restored byte for byte. Making diagrams optional let one mistake through at first, GetOrder's words under the CancelOrder heading, so `TestEveryUseCaseHasAFlow` now requires a diagram for every write. The 10 variants of `orders` behave as before.
- `readable-code-cleanup`: the scaffold is gofmt-clean, passes vet and its tests under `-race`, and has 43 comment lines in 182 lines of code. A reference solution, written in scratch and not shipped, passes the same tests with 4. Its 5 regular-expression graders were tested in Node against the scaffold, the reference solution, 8 planted weak answers and 4 variants that should pass, such as a comment that gives a reason and starts like a definition. All behaved as expected, and so did the graders of the earlier cases. Both changed cases load in `claude plugin eval` with a cost ceiling of zero.

Not run in this revision: `govulncheck`, because the network policy blocks `vuln.go.dev`, and the evals themselves, because each run is a billed model run.

Checked again for the revision on protobuf without comments, with the same tools:

- `buf lint` passes without `COMMENTS`, `buf breaking` against the previous revision finds no breaking change, and `buf generate` reproduces `gen/`, whose only change is the doc comments that came from the proto.
- All five modules: gofmt, `go mod tidy -diff` and `go vet` clean, `golangci-lint run` reporting no issues, and `go test -race` passing, `orders` against PostgreSQL 16 with no test skipped. All 378 relative links and anchors resolve, and all 59 excerpts match their source.
- The planted mistake for a proto field without a comment was replaced by two: a field missing from the guide's field table, and a status missing from the statuses table. The one for a proto changed without regenerating now adds a field. All 40 were caught, and every file was restored byte for byte. The variants of `orders` now add their RPCs without comments. `MarkOrderPaid`, which adds `customer_id` and `payment_id`, passes once the field table describes them, and a new variant without those rows fails: `docs/api.md § Fields does not describe customer_id`. All 11 behave as expected.
- `proto-comments-to-docs`: the scaffold passes `buf lint` with `COMMENTS`. A reference solution, written in scratch and not shipped, passes `buf lint` without it and `buf breaking` against the scaffold. Its 6 regular-expression graders were tested in Node against the scaffold, the reference solution, 11 planted weak answers and 3 variants that should pass. All behaved as expected. Both changed cases load in `claude plugin eval` with a cost ceiling of zero.

Not run in this revision: `govulncheck` and the evals themselves, for the same reasons.

Checked again for the revision on measured targets and database outages, with the same tools:

- `TestUnreachableDatabaseIsUnavailable` and `TestServerRestartCodesAreUnavailable` fail with the previous `classify` and pass with the new one. Two new planted mistakes, one that drops the connection-error check and one that drops the restart codes, were caught, as were the other 40, and every file was restored byte for byte. The 11 variants of `orders` behave as before.
- All five modules: gofmt, `go mod tidy -diff` and `go vet` clean, `golangci-lint run` reporting no issues, and `go test -race` passing, `orders` against PostgreSQL 16 with no test skipped. All 384 relative links and anchors resolve, and all 59 excerpts match their source.
- `design-ticket-scanning` loads in `claude plugin eval` with a cost ceiling of zero.

Not run in this revision: `govulncheck` and the evals themselves, for the same reasons.

The commands for the contract and diagram validators are in [documentation](references/documentation.md#validate-what-tools-can-check).

## Running the evals

Each folder in `evals/` is one case: `prompt.md` is the task as a user would type it, `case.yaml` describes a good result, and each file in `graders/` is one check. Of the 382 graders, 211 are statements a judge model checks against the run, 140 are deterministic (a regular expression over the files created or over one file, a file that must exist, or a count of tool calls), and 31 report whether the skill was loaded, which counts only as an indicator when a baseline runs. The sixteen cases that change, review or document an existing repository, or choose from a platform's offer, start from the files in their `files/` folder.

| Case | What it tests |
|---|---|
| `design-ticket-scanning` | A design from business requirements with no stack given: load, consistency, offline trade-off, security, how the latency target is measured, no code |
| `design-two-workloads` | Different technologies for different workloads on the same platform (an audit log and feature flags) |
| `requested-stack-mongodb-rabbitmq` | An explicitly requested stack with storage other than PostgreSQL, and the guarantees carried over |
| `patterns-shipping-rates` | Patterns where the problem calls for them: one port per carrier, scatter-gather under a deadline, a circuit breaker |
| `no-overengineering-currency-converter` | No infrastructure or pattern that the requirements do not need |
| `skeleton-lambda-webhook` | The same skeleton on a serverless runtime |
| `existing-repo-redis-rate-limit` | An existing repository's technology and structure win: the limit goes in its Redis |
| `stateless-csv-validator` | A service with no storage or outbound dependency |
| `inventory-reservations`, `payment-provider-integration`, `consumer-loyalty-points`, `scheduled-gift-card-expiry`, `streaming-driver-locations`, `adapters-aws-invoice-worker` | The skeleton and the rules across a gRPC service, a provider integration, a Kafka consumer, a batch job, streaming and an AWS worker |
| `existing-repo-archive-product`, `review-order-handler` | A change that keeps a repository's conventions, and a focused review |
| `existing-repo-update-limit` | A new limit and error message kept in step across the constant, the tests, the contract and the README, with the published reason unchanged |
| `small-change-no-unrelated-edits` | A one-value change that leaves the repository's tempting flaws alone and mentions them instead |
| `naming-inconsistent-terms` | One term per concept and operations named for the business, while the published routes and fields keep their names |
| `readable-code-cleanup` | Code that reads without its comments: restating comments, flag parameters, long parameter lists, vague names and magic numbers removed, while the two comments that carry knowledge survive |
| `proto-comments-to-docs` | Comments removed from a proto contract after what they knew moved to the API page, with every published name and number kept |
| `existing-repo-legacy-wire-name` | A new term in the code and docs while a legacy name stays on the wire, mapped in a glossary |
| `second-provider-mail` | A second implementation of a port: a new adapter, routing by tenant, one contract suite for both, and no failover |
| `worker-no-http-api` | Documentation for a worker that serves no HTTP, written from its code, with nothing invented |
| `transport-bindings-legacy-alias` | A drift test that derives names, fixed to accept an RPC-only use case and a legacy route bound to an existing use case, while still catching real drift |
| `docs-drift-review` | A docs review that finds a wrong route in a diagram, an outdated limit, a missing test file and a copied flow, leaves a legacy route and a provider call alone, and adds structural checks |
| `receipt-retry-window` | Duplicate emails after a long provider outage: repeats past the provider's idempotency window or to another provider are dead-lettered, and the README states the real guarantee |
| `panic-log-redaction` | Panic logging that keeps request data out of the logs, with a regression test using synthetic sensitive values |
| `scale-out-to-three-replicas` | An existing service made safe for three replicas and millions of rows with PostgreSQL alone: claimed job, leased relay, isolated poison event, bounded queries, retention |
| `external-api-client-layout` | A new service that calls a provider: the client in `pkg/`, a thin adapter, errors classified, tests in `test/` folders |
| `technology-from-platform` | Technology chosen from the requirements and what the platform runs (MySQL, not the examples' PostgreSQL), with Redis not trusted for a one-time guarantee |

With Claude Code 2.1.269 or newer, from this folder:

```bash
claude plugin eval . --allow-tools Write,Edit,Bash --scaffold
```

It runs every case with and without the skill and writes a report under `evals/results/`. These are real, billed model runs, and the build cases are long: they write a whole service, and take up to 120 turns. Their tags (`design`, `build`, `change`, `review`, `docs`, `naming`, `adapters`, `technology`, `patterns`, `simplicity`, `scaling`, `layout`) let you pick the cheap ones first; the design cases write no code. To check that the cases load without running any model:

```bash
claude plugin eval . --case design-ticket-scanning --runs 1 --ablation none --no-publish --max-cost-usd 0
```

The build cases check their tests only if the sandbox has Go, and the database or broker a case needs; otherwise a run passes those graders by saying what it could not run.
