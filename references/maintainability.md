# Maintainable changes

Read this when you write or review a change, add an implementation of a port, consider a helper or an abstraction, or write the page that tells the next teammate how the service is extended. It covers the shape of code, where each rule lives, what goes in `pkg/` and in a shared module, when an abstraction earns its place, contract suites, small reviewable changes, a worked change and recorded decisions. `// ...` marks omitted lines.

Contents: [a clear success path](#a-clear-success-path) · [one place per rule](#one-place-per-rule) · [shared code](#shared-code-pkg-and-common) · [abstractions earn their place](#abstractions-earn-their-place) · [ports and contract suites](#ports-and-contract-suites) · [test behavior](#test-behavior) · [small, reviewable changes](#small-reviewable-changes) · [show where the next change goes](#show-where-the-next-change-goes) · [record decisions](#record-decisions)

## A clear success path

`example/orders/internal/service/order.go`

```go
func (s *OrderService) CancelOrder(
	ctx context.Context,
	cmd commands.CancelOrderCommand,
) (commands.CancelOrderResult, error) {
	if err := checkIdentity(cmd.TenantID, cmd.CustomerID); err != nil {
		return commands.CancelOrderResult{}, err
	}
	if err := checkIdempotencyKey(cmd.IdempotencyKey); err != nil {
		return commands.CancelOrderResult{}, err
	}
	if !domain.ValidOrderID(cmd.OrderID) {
		return commands.CancelOrderResult{}, domain.ErrInvalidOrderID
	}
	ref := repository.OrderRef{TenantID: cmd.TenantID, CustomerID: cmd.CustomerID, OrderID: cmd.OrderID}
	// The status rule runs inside the repository transaction, after the key
	// is claimed: a replay must get the recorded result even though the
	// order is no longer PLACED.
	out, err := s.repo.UpdateOrder(ctx, cancelOrderKey(cmd), ref, func(o *domain.Order) error {
		return o.MoveTo(domain.OrderCancelled)
	})
	if err != nil {
		return commands.CancelOrderResult{}, err
	}
	return commands.CancelOrderResult{OrderID: out.OrderID, Status: string(out.Status)}, nil
}
```

- Errors return early, and the success path runs down the left margin to the last line. revive's `indent-error-flow`, `early-return` and `superfluous-else` rules flag the nested form.
- Each function has one responsibility that its name states. The state change is visible where it happens (`o.MoveTo`), and every error path ends in a `return`.
- Keep related logic together: a type's validation next to the type, a mapper next to its caller, a use case's steps in one function you can read top to bottom.
- Extract a helper when its name explains a real concept, such as `cancelOrderKey`, which derives the scoped key and the fingerprint of a cancellation. Do not split straightforward code into wrappers that only forward, and do not split a function to meet a line count.
- A comment explains what the code cannot say, as the one above `UpdateOrder` does: why the rule runs after the claim.

## One place per rule

- Each invariant has one authoritative place, and other layers rely on it instead of repeating it: business rules in the domain type (`domain.NewOrder` checks the item limits), storage guarantees in the port's contract (atomic claims, owner scope), and invariants that replicas share at the state owner (a constraint, a conditional write). `example/orders/docs/domain.md` lists each rule with its authoritative place and what else enforces it.
- A protocol limit is not a business rule: the HTTP body limit belongs to `httpapi`, and the item count to the domain, even though both bound one request.
- Services orchestrate, adapters translate, `application` wires. A business rule found in an adapter, or a status code found in a service, is in the wrong place.
- Dependencies are explicit: constructor parameters, no package-level state, no service locator. Reading the constructor tells you everything a type can reach.
- Ports are small and in domain terms. A port has the methods the service calls, with the guarantees it relies on, and no technology words: no transactions, rows, buckets or HTTP statuses.
- A name that several places must agree on, such as a permission, a subject, a header or a reason, is declared once and referred to. Where a second copy is forced, such as a contract file or a gateway's configuration, a test compares them.

## Shared code: pkg and common

A service's code is either about this service or it is not.

| Code | Goes in | Test for it |
|---|---|---|
| A business rule, a use case, a port, a mapping to this service's words | `internal/` | It would make no sense in another service. |
| A client for another system's API, a consumer or server loop, a store helper, a job scheduler, an image or file routine | `pkg/<capability>/`, beside `cmd` and `internal` | It would work unchanged in another service. It takes what it needs as parameters and imports nothing from `internal`, `configs` or `cmd`. |
| Code that two or more services use | the shared `common` module | It has moved there from a `pkg/`, because a second service needed it. |

- `pkg/` packages are named for what they do (`mailapi`, `jetconsumer`, `pgdb`, `idempotency`). `pkg/utils`, `pkg/helpers` and `pkg/common` say nothing and collect everything.
- The adapter stays in `internal/adapter/` and is thin: it translates between the port's words and the `pkg/` package's.
- `domain` and `service` import a `pkg/` package only if it does no I/O, such as an image resize, and the lint configuration lists it by name.
- **Copying is the signal to share.** The second service that needs a server, a panic handler or a lint file moves it to `common`; do not paste it. Before that, leave it in the first service: a shared module built ahead of a second user guesses wrong.
- **A shared module stays smaller than what it serves.** It is a set of small packages, each opt-in, with no call that sets up everything, and no dependency that a service is forced to run. When it grows larger than the services, or every change to it must be released to all of them at once, split it or move code back.
- A shared table is owned by the package that reads and writes it: its migration lives beside that code, or one test compares each service's copy with it.
- Delete exported code that nothing calls.

## Abstractions earn their place

- Add an interface, a type or a pattern when one of these exists: a real variation (two providers, two stores, a per-tenant policy), a test boundary (a remote API, a clock, an ID generator), or a guarantee that needs stating (the repository's atomicity). `example/thumbnails` has no outbound ports, because its image codecs are the standard library's and vary by nothing it must test.
- Choose patterns and adapters from the use case, and record four things in a line each: the problem, the simplest option that works, its trade-offs, and what would justify a different approach ([design-patterns](design-patterns.md#choosing-a-pattern), [technology-selection](technology-selection.md#recording-the-decision)). The examples' stack illustrates the skeleton; it is not a default.
- A new implementation of an existing port, such as a second mail provider or another database, needs its adapter, its wiring in `application`, its configuration, its tests and its docs, and nothing else. If it seems to need a change to the service or the domain, the guarantee is different: revise the port and its contract suite on purpose, in their own change, for every implementation.

## Ports and contract suites

When more than one implementation serves a port, such as a real adapter and an in-memory fake, or two providers, the port's guarantees live in one test suite next to the port, and each implementation runs it ([testing](testing.md#one-contract-suite-per-port)).

- The suite covers what the service relies on: an atomic claim, a replay, a refused reuse, owner scope, one message per notification, refusals and outages classified as the port says. The adapter's own test file covers its mechanism, such as PostgreSQL's lock timeout.
- An in-memory implementation that passes the suite is the service and documentation tests' storage (`repositorytest.Memory`), so those tests rely only on behavior the real store has.
- A guarantee that changes changes the port's comment, the suite and every implementation in one change. A suite that needs an exception for one implementation is a sign that the port promises too much.

## Test behavior

- Test what a caller or an operator can observe: results, stored state, published messages, error reasons and statuses, logs. A test that asserts which private function ran breaks on every refactor and proves nothing about behavior.
- Cover the boundaries (each limit at its maximum and one past it), the failures that matter (an outage, a refusal, a timeout after the other side accepted), retries and replays.
- A refactor keeps the behavior tests unchanged. If one has to change, the refactor changed behavior, or the test was testing internals.
- The documented examples are behavior tests too: a test sends each one to the real handler or broker ([documentation](documentation.md#keep-the-docs-true)).

## Small, reviewable changes

- Touch only what the change needs. No renames, reformatting, dependency upgrades or refactors of code the change does not use. Mention what you noticed instead, so it can be its own change.
- Make the change complete in itself: the code, its tests, the contracts and the docs pages that describe the behavior it changes ([documentation](documentation.md#update-with-the-change)). A changed limit, for example, changes the constant, the contract's bound, the limits table and any example that shows it.
- Keep published names. A clearer word changes the glossary and the code inside the service, not the wire ([domain-language](domain-language.md#vendor-and-legacy-names)).
- One commit holds one change that a reviewer can read in one sitting, with its tests. A service built in a handful of enormous commits cannot be reviewed, bisected or explained later.
- A sentence in the docs that promises a behavior names the test that proves it, such as `TestAJobRunsOncePerPeriodAcrossReplicas`. `doccheck.TestNames` fails when that test is gone ([documentation](documentation.md#write-what-is-true)).
- Report the checks you ran and their results, and the ones you did not run and why.

## Show where the next change goes

Every service's maintenance page, or its README section in a small service, tells the next teammate where a change goes:

- **Where a change goes**: a table of kinds of change, the packages each touches and the tests that guide it.
- **A worked example** of a plausible next change: the need, the design and the simplest option, the packages it touches, the packages it does not touch, and the tests that fail until it is complete.
- **Adding an adapter**: the steps, with the contract suite that proves the new implementation.
- **Contracts and pages to update**, and **compatibility**: what a change must keep working for callers and stored data.

The examples have one each, with a different shape of change:

| Service | Worked change | What it shows |
|---|---|---|
| `example/orders/docs/maintenance.md` | mark an order paid | a new RPC and use case that reuses an existing repository operation, so storage does not change |
| `example/notifications/docs/maintenance.md` | send some tenants' mail through a second provider | a new adapter and a router behind the existing `client.MailClient` port; the service, the domain and the consumer do not change |
| `example/thumbnails/README.md` | accept WebP uploads | a new format in the domain, a decoder in the service and a media type in the contract; the handler, the configuration and the wiring do not change |

A change that needs edits outside the packages its row names is a sign that it changes a guarantee. Say so in the change description.

## Record decisions

Write a short decision record for each significant choice: a store, a broker, a protocol, a consistency model, a pattern with a cost, or a rejected alternative that someone will propose again. Number them in `docs/adr/`, as `0001-nats-kv-for-delivery-records.md`, with four parts:

- **Context**: the problem and the forces, in the service's terms.
- **Decision**: what was chosen, in a sentence or two.
- **Consequences**: what it costs and what it makes easy or hard.
- **What would change it**: the measurement or requirement that would reopen it.

A small service keeps its decisions as a short section of its README (`example/thumbnails`). A decision that is replaced keeps its record, with a link to the one that replaces it.
