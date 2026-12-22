# Design patterns

Read this when a problem looks like it needs a pattern, or when a review meets one. A pattern is a known answer to a recurring problem, so it earns its place only where the code has that problem. The list is not exhaustive and never a checklist: most services need few patterns, and a pattern that is not named here is fine when it passes the same test.

Contents: [choosing](#choosing-a-pattern) · [where patterns sit](#where-patterns-sit-in-the-layers) · [in-process patterns](#in-process-patterns) · [distributed patterns](#distributed-patterns) · [what to avoid](#what-to-avoid)

## Choosing a pattern

1. **Name the problem first**, in the task's terms: "two payment providers with different flows", "the provider fails slowly and blocks every worker", "an event must follow every committed change". No problem, no pattern.
2. **Write the plain version** when there is one case. Introduce the pattern when the second case arrives, or right away when a guarantee depends on it, as an outbox does.
3. **Count its cost**: another indirection to read, a file or a type to maintain, a test seam that may hide a bug. The pattern must remove more than it adds.
4. **Use Go's forms.** A function value is often the whole Strategy. A small interface, defined where it is used, replaces a hierarchy. Wrapping replaces inheritance, and a constructor replaces a factory class.
5. **Keep the layers.** A pattern changes how code is arranged inside a layer, never the import direction. If it seems to need a service that imports an adapter, the pattern is in the wrong layer.
6. **Say why** in the design note or the answer, in a line: the pattern, and the problem it solves here.

## Where patterns sit in the layers

| Layer | Patterns that fit there |
|---|---|
| `domain` | State (legal transitions), Specification (composable business rules), value objects |
| `service` | Strategy (injected functions), Pipeline over ports, saga orchestration |
| ports | The ports are the Adapter pattern's seams; Repository, and its operations as units of work |
| outbound adapters | Decorator (caching, metrics), Circuit breaker, Retry with backoff, Anti-corruption layer, the outbox write and its relay |
| inbound adapters | Decorator as middleware and interceptors, idempotent consumer, dead-letter channel |
| `application` | Factory (it constructs and chooses implementations), Builder by plain construction |

## In-process patterns

**Strategy.** Use it when one step varies by configuration, tenant or test, and the variants share a signature. In Go it is usually a function field or a one-method interface given to the constructor, and `application` chooses which one. `orders` injects its ID generator this way, so tests pass a fixed sequence:

`example/orders/internal/service/order.go`

```go
type OrderService struct {
	repo  repository.OrderRepository
	newID func() string
}
```

Avoid it while there is one variant, and avoid a registry of strategies chosen at run time by name when a `switch` in `application` would do.

**Factory.** Use a constructor, `New<Type>(deps...)`, that returns a concrete type. Choosing between implementations, such as a provider by configuration, is a `switch` in `application`, the one place that may import every adapter. Avoid factory interfaces, and factories for a type with one implementation.

**Builder and options.** Construct with a struct literal or a validated `Config` (`configs`). Functional options suit a shared library with many optional settings; inside a service they hide which settings matter. Avoid builders for objects that a literal can express.

**State.** Use it when an entity's allowed operations depend on its status. The domain type owns the transitions, and a change is persisted with a conditional write or under a lock, because the in-memory check alone cannot stop a concurrent writer:

`example/orders/internal/domain/order.go`

```go
func (s OrderStatus) CanMoveTo(next OrderStatus) bool {
	return s == OrderPlaced && (next == OrderPaid || next == OrderCancelled)
}
// ...
func (o *Order) MoveTo(next OrderStatus) error {
	if !o.status.CanMoveTo(next) {
		return ErrInvalidTransition
	}
	o.status = next
	return nil
}
```

Grow it into a transition table when there are many states. Avoid one type per state: a typed string and one method keep every rule in one place.

**Specification.** Use it when business rules are combined in different ways, such as the eligibility of a coupon or a policy assembled per tenant. Go's form is a predicate type and a few combinators in `domain`:

```go
// Rule reports whether a coupon applies to a cart.
type Rule func(Cart) bool

// All applies when every rule does.
func All(rules ...Rule) Rule {
	return func(c Cart) bool {
		for _, r := range rules {
			if !r(c) {
				return false
			}
		}
		return true
	}
}

func MinTotal(cents int64) Rule { return func(c Cart) bool { return c.TotalCents >= cents } }

// FirstOrder and ShipsTo are built the same way.
var welcome = All(FirstOrder(), MinTotal(2_000), ShipsTo("NL"))
```

Avoid it for one fixed rule, which is a plain function. Never translate specifications into queries generically: a query has its own port method.

**Decorator.** Use it to add a concern around a port or a handler without changing either: logging, metrics, authentication, deadlines, caching. Middleware and interceptors are decorators (`grpcapi/interceptors.go` and `httpapi/middleware.go` in `orders`). A decorator of an outbound port lives in its own outbound adapter package, takes the port's interface rather than another adapter, and keeps the port's contract, tenant scope included:

```go
// ProductRepository is a repository.ProductRepository that answers repeated
// reads from memory for up to ttl. Writes go through and evict the entry on
// this replica; other replicas see the change when their entry expires, so
// ttl is the staleness bound callers accept.
type ProductRepository struct {
	next repository.ProductRepository
	ttl  time.Duration
	max  int
	now  func() time.Time

	mu      sync.Mutex
	entries map[key]entry
}

type key struct{ tenantID, id string }

// Get answers from memory while the entry is fresh. Errors, absence
// included, are never cached.
func (r *ProductRepository) Get(ctx context.Context, tenantID, id string) (domain.Product, error) {
	k := key{tenantID, id} // the tenant is part of every key
	r.mu.Lock()
	e, ok := r.entries[k]
	r.mu.Unlock()
	if ok && r.now().Before(e.expires) {
		return e.product, nil
	}
	p, err := r.next.Get(ctx, tenantID, id)
	if err != nil {
		return domain.Product{}, err
	}
	r.mu.Lock()
	if len(r.entries) >= r.max {
		clear(r.entries) // crude, but bounded
	}
	r.entries[k] = entry{product: p, expires: r.now().Add(r.ttl)}
	r.mu.Unlock()
	return p, nil
}
```

`application` composes it: `cache.NewProductRepository(postgres.NewProductRepository(pool), 30*time.Second, 10_000, time.Now)`. Avoid stacking decorators whose order matters without a test that fixes the order, and avoid a cache decorator in front of a read that guards an invariant.

**Observer.** Use it when several parts react to one change. Inside a process it is a hub with bounded subscriber buffers, a policy for slow subscribers, and an owner that stops it ([streaming](streaming.md)). Between services it is an event through a broker. Avoid an in-process observer for anything that must survive a crash: that is an outbox and a broker.

**Pipeline.** Use it for streams and batches where stages run at different speeds, such as read, check and write. Bounded channels give backpressure, a fixed number of workers bounds the parallel stage, and the first error stops every stage. This version uses only the standard library, so it may live in `service`:

```go
// Run passes what read produces through transform, on a fixed number of
// workers, into write. The channels are bounded, so a slow write slows the
// read instead of filling memory. The first error cancels every stage, and
// Run returns it once all of them have stopped. read and write must return
// when ctx ends.
func Run[In, Out any](
	ctx context.Context,
	read func(context.Context, chan<- In) error,
	transform func(context.Context, In) (Out, error),
	write func(context.Context, <-chan Out) error,
	workers int,
) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	in := make(chan In, workers)
	out := make(chan Out, workers)

	var stages, transformers sync.WaitGroup
	stages.Go(func() {
		defer close(in)
		if err := read(ctx, in); err != nil {
			cancel(err)
		}
	})
	for range workers {
		transformers.Go(func() {
			for v := range in {
				r, err := transform(ctx, v)
				if err != nil {
					cancel(err)
					return
				}
				select {
				case out <- r:
				case <-ctx.Done():
					return
				}
			}
		})
	}
	stages.Go(func() {
		transformers.Wait()
		close(out)
	})
	stages.Go(func() {
		if err := write(ctx, out); err != nil {
			cancel(err)
		}
	})
	stages.Wait()
	return context.Cause(ctx)
}
```

Avoid it for a request that runs a few steps in order: function calls are the pipeline there. When results must keep the input's order, number the items and reorder at the end.

The Specification, Decorator and Pipeline snippets are not part of `example/`. They were compiled and tested in a scratch module with `-race`, 20 runs each, covering tenant separation, expiry, uncached errors, the size bound, eviction on save, and errors in each stage of the pipeline without leaked goroutines.

## Distributed patterns

Each of these trades local simplicity for a guarantee across processes. Name the guarantee, or leave the pattern out.

**Retry with backoff and jitter.** Use it for transient failures of operations that are safe to repeat: exponential delays with full jitter, a cap, a bounded number of attempts and the provider's `Retry-After` where it sends one (the consumer in `example/notifications`). Avoid retrying what is not safe to repeat, and retrying at several layers at once, which multiplies the attempts.

**Circuit breaker.** Use it when a dependency fails slowly and the waits pile up: after enough failures in a window, calls fail at once with `errs.ErrUnavailable`, and a probe later tests recovery. It belongs in the outbound adapter of that dependency, one per dependency, after deadlines and bounded retries are in place, because those come first. Use a maintained library or a small counter of your own, and export its state as a metric. Avoid it in front of a dependency that already fails fast, and in front of the store the service cannot work without, where failing fast changes nothing.

**Bulkhead and rate limiting.** Use them to keep one dependency or one tenant from exhausting what others share: a semaphore per dependency, a limit per tenant that answers `ResourceExhausted`. They live in adapters.

**Idempotent consumer and dead-letter channel.** Every consumer that causes effects needs both: deduplication by the event's identity, committed with the effect ([idempotency](idempotency.md)), and a place for messages that cannot succeed. `example/notifications` is the worked example.

**Transactional outbox.** Use it when an event or a remote call must follow a committed change, and losing it or sending it without the change is wrong. The repository writes the event in the same atomic unit as the change; a relay with its own `Run(ctx)` publishes what is pending and marks it sent: the loop is a `pkg/` package, and the queries on the service's table are its outbound adapter's. The relay publishes at least once, so consumers deduplicate, and a row that always fails must not hold up the others ([scaling](scaling.md#outbox-relay)). Avoid it when nothing is committed alongside, such as a consumer that only calls a provider: a claim and the provider's idempotency key do that job.

**Saga.** Use it for a business operation that spans services or stores that cannot share a transaction: each step is idempotent with a stable key, has a compensation when it can be undone, and the saga's state is persisted so that a crash resumes it. An orchestrator in one service's `service` layer suits several steps that need one view of the progress; choreography by events suits two or three loosely coupled steps. Avoid it when one service owns all the state: that is one transaction.

**CQRS.** Use it when reads and writes differ in shape or in scale: a separate read model, kept current by events or by the write path, with its staleness stated. The light form is separate query ports or methods over the same store, which needs no new infrastructure. Avoid a second store and projections for ordinary CRUD.

**Event sourcing.** Use it when the history is itself the requirement: an audit that must be complete, state at a past time, or rebuilding views from what happened. It costs event versioning for as long as events are kept, projections, snapshots and harder corrections. Avoid it as a default way to store state.

**Anti-corruption layer.** Use it whenever a vendor's or a legacy system's model differs from yours. The outbound adapter translates in both directions, and nothing of the other model reaches the port. `mailclient` turns the provider's statuses into error kinds.

**Repository and unit of work.** One repository per aggregate, in domain terms. A repository method is the unit of work: it owns the transaction or other atomic unit and its helpers take the open handle (SKILL.md §10). Avoid a unit-of-work object passed through the service, which leaks the transaction across the layer.

## What to avoid

- **Global state and singletons.** Pass dependencies through constructors. Package-level variables hold only constants, compiled patterns and sentinel errors.
- **A service locator or a dependency-injection container.** `application` wires by hand, and that is the whole container. Keep a code-generating injector only where the project already uses one.
- **A generic `Repository[T]`.** Each aggregate has its own operations and guarantees.
- **An interface for every struct.** Ports are interfaces because the architecture needs the seam. Elsewhere, define an interface where it is consumed, when a second implementation or a test needs it.
- **An event bus inside one process** in place of direct calls. It hides the flow and loses events on a crash.
- **Patterns as a résumé.** CQRS, event sourcing, sagas and circuit breakers each answer a requirement. Without that requirement they are cost.
