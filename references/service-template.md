# Service template

This walks through `example/orders` from the entry point inward. Its adapters are gRPC, HTTP and PostgreSQL, but the entry point, application, configuration, ports, service and domain look the same with any others: `example/notifications` has a consumer, a key-value store and a vendor client in the same places, and `example/thumbnails` has HTTP alone. The adapters themselves are covered in [grpc](grpc.md), [http](http.md), [postgres](postgres.md) and [adapters](adapters.md). Excerpts are copied from the example; `// ...` marks omitted lines.

Read it whole when you create a service. For a focused change or a review, read only the section it touches:

- [Entry point](#entry-point): `main`, signals and the exit status
- [Application](#application): wiring, unwinding a failed startup, running the servers, draining
- [Configuration](#configuration): defaults, validation and the order of the time limits
- [Inbound port](#inbound-port): commands, results and the interface the transports call
- [Service](#service): the use cases and the [order of a keyed write](#write-execution-order)
- [Compile-time checks, mappers and IDs](#compile-time-checks-mappers-and-ids)
- [Domain](#domain): the entity, its invariants, limits and business errors
- [Outbound port](#outbound-port): the repository contract and its suite
- [Documentation](#documentation): the pages and tests a new service starts with

## Entry point

`example/orders/cmd/orders/main.go`

```go
func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		// Startup and shutdown errors are written for operators: they name
		// settings and operations, never secret values.
		slog.Error("orders stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// After the first signal, restore default handling: a second signal
	// kills the process instead of waiting for the drain.
	context.AfterFunc(ctx, stop)

	app, err := application.New(ctx)
	if err != nil {
		return err
	}
	return app.Run(ctx)
}
```

- `main` sets up logging and turns the result of `run` into an exit code. `run` returns its error, so deferred cleanup happens before the process exits.
- Log the error itself. Startup errors name settings and operations: `config.Load` never includes values, and pgx removes the password from connection-string errors.
- Workers and jobs have the same shape. A finite job's `Run` returns when its work is done.

## Application

`example/orders/internal/application/app.go`

```go
type App struct {
	components []component
	closers    []func() // released in reverse order once every component stopped
}
// ...
// New releases what it already opened when a step fails. ctx bounds startup and
// the lifetime of background work such as key refresh.
func New(ctx context.Context) (_ *App, err error) {
	cfg, err := configs.Load()
	if err != nil {
		return nil, err
	}
	a := &App{}
	defer func() {
		if err != nil {
			a.release()
		}
	}()

	pool, err := pgdb.NewPool(ctx, cfg.DB)
	if err != nil {
		return nil, err
	}
	a.closers = append(a.closers, pool.Close)
// ...
	orders := service.NewOrderService(postgres.NewOrderRepository(pool), service.NewID)
	// This example exposes both transports. Wire only the ones your service has.
	a.components = []component{
		grpcapi.NewServer(cfg.GRPC, cfg.Shutdown, verifier, orders),
		httpapi.NewServer(cfg.HTTP, cfg.Shutdown, verifier, orders),
		jobs.NewScheduler(jobs.NewPostgresClaimer(pool), deleteOldKeys(pool, cfg.Retention)),
	}
	return a, nil
}
// ...
// Run runs every component until ctx ends or one fails, waits for all of them
// to drain, then releases the dependencies. It returns the first failure.
func (a *App) Run(ctx context.Context) error {
	defer a.release()
	g, ctx := errgroup.WithContext(ctx)
	for _, c := range a.components {
		g.Go(func() error { return c.Run(ctx) })
	}
	return g.Wait()
}
// ...
func (a *App) release() {
	for _, c := range slices.Backward(a.closers) {
		c()
	}
}
```

- `application` is the only package that knows every concrete type. It defines the small `component` interface it needs, and nothing outside it implements a lifecycle framework.
- Register a closer as soon as a resource opens. If a later step fails, the deferred `release` closes everything already opened, in reverse order.
- `Run` returns only after every component has drained, so no request or job runs against a closed pool.
- Periodic work goes through the scheduler, which lets one replica claim each run ([scaling](scaling.md#jobs-and-schedulers)); never start a ticker of your own in `application` or in a service.
- Check required dependencies before serving. `pgdb.NewPool` checks that the database answers with its limits in force. `auth.NewJWKSVerifier` fails startup when the token signing keys cannot be loaded:

`example/orders/pkg/auth/jwt.go`

```go
// NewJWKSVerifier verifies with the signing keys of the issuer's JWKS, which it
// refreshes in the background until ctx ends. It fails if the keys cannot be
// loaded now: keyfunc by default starts anyway, and every request would then
// fail as unauthenticated.
func NewJWKSVerifier(ctx context.Context, issuer, audience, jwksURL string) (*JWTVerifier, error) {
	failFast := false
	keys, err := keyfunc.NewDefaultOverrideCtx(ctx, []string{jwksURL}, keyfunc.Override{
		NoErrorReturnFirstHTTPReq: &failFast,
	})
	if err != nil {
		return nil, fmt.Errorf("load token signing keys: %w", err)
	}
	return NewJWTVerifier(issuer, audience, keys.Keyfunc), nil
}
```

The verifier is the deployment-specific part. Replace it if your platform proves identity another way, such as mTLS or an assertion signed by a gateway. Never substitute a verifier that allows everyone, not even temporarily.

## Configuration

A `pkg/` or shared package declares the settings it needs as a struct with `env` tags, and the service's `Config` is made of them. Defaults and the rules between settings stay in the service:

`example/orders/configs/config.go`

```go
type Config struct {
	Auth      Auth
	DB        pgdb.Options
	GRPC      grpcserver.Config
	HTTP      HTTP
	Shutdown  config.Shutdown
	Retention Retention
}
// ...
// Retention bounds how long a table's rows are kept, so no table grows without
// limit.
type Retention struct {
	// IdempotencyKeys is how long a retry finds its first result: longer than
	// any client retries, because a later retry runs as a new request.
	IdempotencyKeys time.Duration `env:"IDEMPOTENCY_RETENTION"`
	CleanupEvery    time.Duration `env:"CLEANUP_INTERVAL"`
}
// ...
// Load returns errors that name settings, never their values.
func Load() (Config, error) {
	var c Config
	if err := config.Load(&c, config.Env()); err != nil {
		return Config{}, fmt.Errorf("load config: %w", err)
	}
	setDefault(&c.DB.ConnectTimeout, 5*time.Second)
	setDefault(&c.DB.StatementTimeout, 5*time.Second)
	setDefault(&c.DB.LockTimeout, 2*time.Second)
// ...
	if err := c.validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}
	return c, nil
}
// ...
type checks []error
// ...
func (c *checks) require(ok bool, msg string) { //nolint:revive // ok is the rule that failed, not a mode switch
// ...
func (c Config) validate() error {
	var problems checks
	problems.require(c.Auth.Issuer != "" && c.Auth.Audience != "" && c.Auth.JWKSURL != "",
		"AUTH_ISSUER, AUTH_AUDIENCE and AUTH_JWKS_URL are required")
	c.validateDB(&problems)
	c.validateServers(&problems)
	problems.require(c.Retention.IdempotencyKeys > 0 && c.Retention.CleanupEvery > 0,
		"IDEMPOTENCY_RETENTION and CLEANUP_INTERVAL must be positive")
	return errors.Join(problems...)
}
// ...
	// PostgreSQL takes whole milliseconds and treats 0 as "no limit", so
	// compare the values it will actually receive.
	problems.require(c.DB.LockTimeout.Milliseconds() >= 1, "DB_LOCK_TIMEOUT must be at least 1ms")
	problems.require(c.DB.IdleInTxTimeout.Milliseconds() >= 1, "DB_IDLE_IN_TX_TIMEOUT must be at least 1ms")
	problems.require(c.DB.LockTimeout.Milliseconds() < c.DB.StatementTimeout.Milliseconds(),
		"DB_LOCK_TIMEOUT must be shorter than DB_STATEMENT_TIMEOUT")
	problems.require(c.DB.StatementTimeout < c.GRPC.CallTimeout && c.DB.StatementTimeout < c.HTTP.RequestTimeout,
		"DB_STATEMENT_TIMEOUT must be shorter than GRPC_CALL_TIMEOUT and HTTP_REQUEST_TIMEOUT")
```

- Load configuration once, at startup, and pass each section by value to the constructor that needs it. No globals, and no environment reads anywhere else.
- Services never see configuration. Pass them the values they need.
- Load only what the active capabilities need. Required values fail startup. `Load` sets the defaults, and `validate` reports every problem at once, in one method per area so that it stays readable.
- Compare limits as their consumer receives them. PostgreSQL takes whole milliseconds, so `1500µs` becomes `1`.
- Hold credentials, and connection strings that contain them, in `config.Secret` ([shared-modules](shared-modules.md)).

## Inbound port

`example/orders/internal/port/inbound/commands/order.go`

```go
// Package commands holds the use cases that transports call. TenantID and
// CustomerID in every command come from the verified caller, never from request
// fields.
package commands
// ...
// OrderCommands holds the service's use cases. Each transport binds its
// operations to them under the operations' published names, which may differ,
// such as a legacy one: docs/domain.md § Use cases lists the bindings, and the
// adapters' tests hold them to it.
type OrderCommands interface {
	PlaceOrder(context.Context, PlaceOrderCommand) (PlaceOrderResult, error)
	CancelOrder(context.Context, CancelOrderCommand) (CancelOrderResult, error)
	GetOrder(context.Context, GetOrderCommand) (GetOrderResult, error)
}

// PlaceOrderCommand carries one IdempotencyKey per intended order.
type PlaceOrderCommand struct {
	TenantID       string
	CustomerID     string
	Items          []OrderItem
	IdempotencyKey string
}

// PlaceOrderResult is the order that the key created. Status is the status
// at creation: a replay returns PLACED even after the order changed.
type PlaceOrderResult struct {
	OrderID string
	Status  string
}
```

Methods take `(ctx, Command)` and return `(Result, error)` by value. Fields are primitives, and enums cross the boundary as strings. Domain and generated types never appear here. The method names are the use cases' names, the same in the RPCs, the OpenAPI operation IDs, the flows and the tests ([domain-language](domain-language.md)).

## Service

`example/orders/internal/service/order.go`

```go
type OrderService struct {
	repo  repository.OrderRepository
	newID func() string
}
// ...
// NewOrderService needs newID to return a new unique ID on every call: NewID in
// production, a fixed sequence in tests.
func NewOrderService(repo repository.OrderRepository, newID func() string) *OrderService {
	return &OrderService{repo: repo, newID: newID}
}
// ...
// NewID returns a random 26-character ID (130 bits). An unguessable ID is
// not an access check: every lookup still scopes by tenant and owner.
func NewID() string { return rand.Text() }
// ...
// PlaceOrder checks only what every release accepts before the key is claimed:
// the caller and the key. The business rules run in create, after the claim, so
// a retry of a request that succeeded gets the recorded outcome even if a later
// release has tightened the rules.
func (s *OrderService) PlaceOrder(
	ctx context.Context,
	cmd commands.PlaceOrderCommand,
) (commands.PlaceOrderResult, error) {
	if err := checkIdentity(cmd.TenantID, cmd.CustomerID); err != nil {
		return commands.PlaceOrderResult{}, err
	}
	if err := checkIdempotencyKey(cmd.IdempotencyKey); err != nil {
		return commands.PlaceOrderResult{}, err
	}
	out, err := s.repo.PlaceOrder(ctx, cmd.TenantID, placeOrderKey(cmd), func() (*domain.Order, error) {
		return domain.NewOrder(
			s.newID(),
			domain.Owner{TenantID: cmd.TenantID, CustomerID: cmd.CustomerID},
			toDomainItems(cmd.Items),
		)
	})
	if err != nil {
		return commands.PlaceOrderResult{}, err
	}
	return commands.PlaceOrderResult{OrderID: out.OrderID, Status: string(out.Status)}, nil
}
// ...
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
```

### Write execution order

1. The inbound adapter authenticates the caller, checks the action against its access policy and puts the verified tenant and principal into the command.
2. The service checks what every release accepts: the identity, the key's bounds and the form of identifiers such as the order ID. These checks are part of the contract. Relax them if you must, but never tighten them while stored keys can still be replayed.
3. The service builds the scoped key and the fingerprint from the request. Generated values, such as IDs and timestamps, never enter the fingerprint.
4. The service makes one atomic repository call and passes the business rules in as a function. The repository resolves the key before it reads mutable state or runs the rules. For new work it loads the state under a lock, runs the rules, writes, records the outcome and commits. A replay returns the recorded outcome without running the rules, so it survives a release that tightens them ([idempotency](idempotency.md)).
5. The service returns the committed result. On error it returns the zero result and the error unchanged, and the inbound adapter maps it.

Reads skip the key, but they are scoped the same way: a lookup matches the verified tenant and customer. Never call a remote service between steps 4 and 5 while the transaction is open.

## Compile-time checks, mappers and IDs

`example/orders/internal/service/base.go`

```go
var _ commands.OrderCommands = (*OrderService)(nil)
```

`example/orders/internal/service/idempotency.go`

```go
// digest hashes parts with a length prefix on each, so different part lists
// never produce the same input: "a:b"+"c" and "a"+"b:c" differ. Keep the
// encoding stable for as long as keys are retained.
func digest(parts ...string) string {
	var b []byte
	for _, p := range parts {
		b = fmt.Appendf(b, "%d:%s|", len(p), p)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
```

`placeOrderKey` and `cancelOrderKey`, in `service/order.go`, build each operation's scoped key and fingerprint from the request ([idempotency](idempotency.md) shows them).

- Put one assertion per inbound port in `base.go`. Don't embed fallback implementations to make a type satisfy a port. If an operation is genuinely unavailable, define a smaller port.
- Mappers are plain functions next to their callers: `toDomainX` and `toCommandX` in the service, `toProtoX` and `toCommandX` in the adapters.
- IDs come from `crypto/rand.Text` or UUIDs, whichever suits the store and the contract. An unguessable ID is never an authorization check.
- Never build a key or fingerprint with `%v` on maps or structs: the output is not a stable canonical form.

## Domain

`example/orders/internal/domain/order.go`

```go
// OrderStatus is where an order is in its lifecycle. The values are stored
// in the database as they are, so never rename one.
type OrderStatus string

const (
	OrderPlaced    OrderStatus = "PLACED"
	OrderPaid      OrderStatus = "PAID"
	OrderCancelled OrderStatus = "CANCELLED"
)
// ...
func (s OrderStatus) CanMoveTo(next OrderStatus) bool {
	return s == OrderPlaced && (next == OrderPaid || next == OrderCancelled)
}

type Item struct {
	SKU      string
	Quantity int32
}

// Order is a customer's order. Its fields are private, so every change goes
// through a method that keeps the invariants.
type Order struct {
	id         string
	tenantID   string
	customerID string
	status     OrderStatus
	items      []Item
}

type Owner struct {
	TenantID   string
	CustomerID string
}

// NewOrder checks a new order against the current business rules. It fails
// with ErrInvalidItemCount, ErrInvalidSKU or ErrInvalidQuantity for bad
// input, and with ErrInvalidOrder, an internal error, for a malformed ID or a
// missing owner.
func NewOrder(id string, owner Owner, items []Item) (*Order, error) {
	if !ValidOrderID(id) || owner.TenantID == "" || owner.CustomerID == "" {
		return nil, ErrInvalidOrder
	}
	if len(items) == 0 || len(items) > MaxItemsPerOrder {
		return nil, ErrInvalidItemCount
	}
	for _, it := range items {
		if !validSKU(it.SKU) {
			return nil, ErrInvalidSKU
		}
		if it.Quantity < 1 || it.Quantity > MaxQuantity {
			return nil, ErrInvalidQuantity
		}
	}
	return &Order{
		id: id, tenantID: owner.TenantID, customerID: owner.CustomerID,
		status: OrderPlaced, items: slices.Clone(items),
	}, nil
}

// RestoreOrder rebuilds an order read from storage. It checks structural
// invariants only, because creation limits may have changed since the order
// was stored. Bad data fails with ErrCorruptOrder, an internal error.
func RestoreOrder(id string, owner Owner, status OrderStatus, items []Item) (*Order, error) {
// ...
// MoveTo changes the status, or fails with ErrInvalidTransition. Persist the
// change under a row lock or a conditional write: this check alone cannot
// stop a concurrent writer.
func (o *Order) MoveTo(next OrderStatus) error {
	if !o.status.CanMoveTo(next) {
		return ErrInvalidTransition
	}
	o.status = next
	return nil
}

// ValidOrderID must keep accepting every form of ID the service has ever issued.
func ValidOrderID(id string) bool { return fits(id, MaxOrderIDBytes, idChar) }

func validSKU(s string) bool { return fits(s, MaxSKUBytes, skuChar) }

// The allowlists also keep out bytes that PostgreSQL rejects in text, such as
// NUL and invalid UTF-8, which would otherwise surface as server errors.
func fits(s string, limit int, ok func(byte) bool) bool {
```

`example/orders/internal/domain/errors.go`

```go
// Limits on client input. Validation and the messages below both use them,
// so a limit changes in one place.
//
// The key and order ID limits are checked before a keyed write claims its
// key, so they belong to the API contract: relax them if you must, but never
// tighten them while stored keys can still be replayed. The order limits are
// business rules, checked after the claim, and may change in any release.
const (
	MaxIdempotencyKeyBytes = 128
	MaxOrderIDBytes        = 64
	MaxItemsPerOrder       = 100
	MaxSKUBytes            = 64
	MaxQuantity            = 10_000
)

// Business errors. Reasons are published: never rename or reuse one.
var (
	ErrInvalidIdempotencyKey = errs.New(errs.Invalid, "INVALID_IDEMPOTENCY_KEY",
		fmt.Sprintf("idempotency key must be 1 to %d bytes", MaxIdempotencyKeyBytes))
	ErrIdempotencyKeyReused = errs.New(errs.Invalid, "IDEMPOTENCY_KEY_REUSED",
		"idempotency key was already used for a different request")
	ErrInvalidOrderID = errs.New(errs.Invalid, "INVALID_ORDER_ID",
		fmt.Sprintf("order id must be 1 to %d characters from A-Z, a-z, 0-9, '_' and '-'", MaxOrderIDBytes))
	// ...
	ErrOrderNotFound = errs.New(errs.NotFound, "ORDER_NOT_FOUND", "order not found")

	ErrInvalidTransition = errs.New(errs.FailedPrecondition, "INVALID_STATUS_TRANSITION",
		"the order's current status does not allow this change")

	// Internal errors: the caller cannot fix them. Their reasons appear in
	// logs, never in responses.
	ErrIdentityRequired = errs.New(errs.Internal, "IDENTITY_REQUIRED", "verified tenant and customer are required")
	// ...
)
```

- Make fields private where a direct change would bypass an invariant, and copy slices and maps on the way in and out. Plain values such as `Item` may have exported fields.
- An entity's methods all use pointer receivers. Constructors return a pointer.
- `RestoreOrder` rebuilds stored state. It checks structure, not today's creation limits, and reports corrupt rows as internal errors. Never restore an unknown status as a default one.
- Legal transitions live in the domain. Persist them under a row lock or with a conditional write.
- Limits are exported constants that both the validation and the messages use. Say which are contract limits, checked before a key is claimed and never tightened, and which are business rules that may change in any release.
- Validate every identifier a caller sends, not only for emptiness: its length and characters. PostgreSQL rejects NUL and invalid UTF-8 in `text`, so an unchecked ID turns a bad request into a server error (`ValidOrderID`, checked by `GetOrder` and `CancelOrder` before storage).
- Represent money as a currency plus checked integer minor units, or as an explicitly specified exact decimal. Never use binary floating point. Define the precision, rounding and sign rules: positive payment amounts, zero balances and signed ledger entries validate differently.
- Domain types carry no storage or wire tags. Those belong to the adapters.

## Outbound port

`example/orders/internal/port/outbound/repository/order.go`

```go
// OrderRepository stores orders.
//
// Keyed methods are atomic: they claim the key, apply the change and record
// the outcome in one transaction. A replay with the same fingerprint returns
// the recorded outcome without applying the change again, and a different
// fingerprint fails with domain.ErrIdempotencyKeyReused. A failed attempt
// records nothing, so the client may retry it with the same key.
//
// The business rules come in as functions (create, update) that run only
// after the claim. A replay never runs them, so it succeeds even if the
// rules or the state have changed since the first attempt.
type OrderRepository interface {
	// PlaceOrder claims key in tenantID's scope, then calls create and
	// inserts the order it returns. It returns create's error unchanged.
	PlaceOrder(
		ctx context.Context,
		tenantID string,
		key IdempotencyKey,
		create func() (*domain.Order, error),
	) (OrderOutcome, error)

	// UpdateOrder locks the order, applies update and saves the result under
	// key. It fails with domain.ErrOrderNotFound if the order is absent or
	// belongs to someone else, and returns update's error unchanged.
	UpdateOrder(
		ctx context.Context,
		key IdempotencyKey,
		ref OrderRef,
		update func(*domain.Order) error,
	) (OrderOutcome, error)

	// GetOrder returns the order, or domain.ErrOrderNotFound if it is absent
	// or belongs to someone else.
	GetOrder(ctx context.Context, ref OrderRef) (*domain.Order, error)
}
```

- Document atomicity, absence and replay behavior on the interface, where callers read them.
- Report absence, including invisibility, as `domain.ErrOrderNotFound`, so callers cannot tell another tenant's order from a missing one.
- A rule that must run after the claim, or see locked state, is passed in as a function, such as `create` or `update`. The rule stays in the domain and the I/O in the adapter.
- Lookups carry the full scope (`OrderRef`: tenant, owner, ID), so a call cannot forget it.
- The same promises are a test suite, `repositorytest.OrderRepository`, next to the port. The PostgreSQL adapter and the in-memory `repositorytest.Memory`, which the service and docs tests use, both run it ([testing](testing.md#one-contract-suite-per-port)).

## Documentation

A new service starts with its documentation, written as the code is: a README, the contracts in `api/` (or in `contracts` for protobuf), and the pages under `docs/` that it needs. `example/orders` has the full set, `example/notifications` the set of a consumer, and `example/thumbnails` one README. [documentation](documentation.md) says what each page holds and how drift tests keep it true; the tests sit next to the code they compare, in the package's `test/` folder, such as `httpapi/test/openapi_test.go` for the route table.
