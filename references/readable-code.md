# Readable code

Read this when you write or review Go code. It covers names, the shape of functions and their parameters, and the few places where a comment earns its line. The goal is code that a teammate understands from its names and types alone, so that almost no comments are needed. The comments that remain say what the code cannot: why, what callers rely on, and what breaks if it changes. `// ...` marks omitted lines.

Contents: [names](#names) · [Go conventions](#go-conventions) · [functions and parameters](#functions-and-parameters) · [comments](#comments) · [before and after](#before-and-after) · [review](#review)

## Names

Name things for the reader at the call site. That reader sees a name, its arguments and its result, but not its declaration or its comment. If they have to open the declaration to know what a call does, the name is not done.

| Rule | Write | Not |
|---|---|---|
| The domain's word, one per concept ([domain-language](domain-language.md)) | `CancelOrder`, `fingerprint`, `scopedKey` | `DeleteOrder`, `hash`, `key2` |
| Say what it is or does, precisely | `MakeThumbnail`, `claimDueDeliveries`, `retryable(err)` | `ProcessData`, `round`, `handle`, `doWork`, `info`, `mgr` |
| Put the unit in the name when the type does not carry it | `amountMinor`, `MaxBodyBytes`, `lease time.Duration` | `amount`, `MaxBody`, `timeoutSecs int` |
| Make a name's length match its scope | `i`, `err`, `ctx`, `o` in a few lines; `pendingDeliveries`, `nextAttemptAt` beyond that | `x`, `p`, `tmp` that live for twenty lines or cross a function boundary |
| Give one name one meaning in a file | `caller` and `cursor` | `c` for a caller in one function and a cursor in the next |
| Keep conventional short names for their convention | `w http.ResponseWriter`, `r *http.Request`, `t *testing.T` | `w` for a repository write, `r` for a record |
| Name a variable for what it holds | `rules, found := ...` | `found := ...` followed by `found.Found` |
| Make a predicate read as a fact | `ready`, `o.IsZero()`, `limits.HasDefault()`, `s.CanMoveTo(next)` | `flag`, `check`, `status bool` |
| Use one verb per kind of check, the same way everywhere | `Valid…` and `Is…` return a bool, `Check…` returns an error, `Parse…` returns a value and an error | `Check()` that returns a bool in one type and an error in the next |
| Name a constant or a value whose meaning is not visible | `MaxItems`, `pageTokenChars = 22`, `retryAfter := backoff(attempt)` | `50`, `[:22]`, an expression repeated in three places |

- **Use the words the field already uses.** A limit is a `limit` or a `quota`, a wait is a `timeout`, a failure is an `error`, a permission check is a `check`. A private metaphor (`room` for quota, `door` for an endpoint, `patience` for a timeout, `refusal` for an error) has to be learned before the code can be read, and it spreads. Coin a word only for a concept the business has, and put it in the glossary. Shared packages need a glossary too once they have words of their own.
- A name that needs "and" (`validateAndSave`) is two functions, or one function with a name for the whole (`placeOrder`).
- Avoid verbs that hide the effect: `Process`, `Handle`, `Manage`, `Do`, `Execute`, or `Update` for a specific transition ([domain-language](domain-language.md#operation-names)).
- Rename when the meaning changes. A name that was right for the first version and is wrong now costs every later reader.

## Go conventions

Hand-written code follows Go's conventions inside the skill's own names for layers and ports (`<Area>Commands`, `<Verb><Noun>Command`, `<Aggregate>Repository`, `<Name>Client`, SKILL.md §5).

| Rule | Write | Not |
|---|---|---|
| Package names are short, lowercase, one word, and say what the package provides | `httpapi`, `natskv`, `repositorytest` | `http_api`, `utils`, `helpers`, `models` |
| Initialisms keep one case | `OrderID`, `orderID`, `JWKSURL`, `HTTPServer` | `OrderId`, `JwksUrl` |
| Receivers are one or two letters, the same on every method | `func (o *Order)` | `this`, `self`, `order` on one method and `o` on the next |
| No stutter: the package name is part of every use | `postgres.OrderRepository`, `config.Secret`, `errs.New` | `postgres.PostgresOrderRepository`, `errs.NewError` |
| The receiver supplies the context | `order.Valid()`, `s.CanMoveTo(next)` | `order.OrderIsValid()`, `CheckStatusTransition(s, next)` |
| No suffix or prefix that adds nothing | `OrderService`, `Order` | `OrderServiceImpl`, `OrderStruct`, `IOrderRepository` |
| Getters without `Get` | `o.Status()` | `o.GetStatus()`, except in generated protobuf code |
| Errors: `ErrX` values, `XError` types | `ErrOrderNotFound`, `ValidationError` | `OrderNotFoundErr`, `ErrorValidation` |
| No name that hides a builtin or differs from another only in case | `count`, `loadFields` beside `Load` | `len`, `min`, `new`; `check` beside `Check` |

- The wire keeps its own conventions: `order_id` in protobuf and JSON, `Idempotency-Key` in HTTP headers, `HTTP_MAX_BODY_BYTES` in the environment, `notifications.requested` for subjects, `snake_case` in SQL. Adapters map between them and the Go names.
- Generated code stays under generator control. Fix a generated name in the `.proto` or the generator options, never in `gen/`. Lint skips generated files (`generated: lax`).
- revive's `var-naming`, `receiver-naming`, `error-naming`, `exported` (stutter only), `confusing-naming` and `redefines-builtin-id` rules catch the mechanical cases ([testing](testing.md#lint-configuration)). Vague names, wrong terms and reused short names are for review.

## Functions and parameters

- A function does one thing that its name states, and reads top to bottom: errors return early, and the success path runs down the left margin ([maintainability](maintainability.md#a-clear-success-path)).
- No boolean flag parameters. `CheckNote(note, true)` says nothing at the call site. Write two functions (`CheckRequiredNote`, `CheckOptionalNote`), or pass a value of a named type (`NoteRequired`). revive's `flag-parameter` rule flags a bool that steers a function's flow.
- At most five parameters. Several of one type in a row, which a caller can swap without a compiler error (`tenantID, customerID, orderID string`), become a struct with named fields, such as `repository.OrderRef`, or get types of their own. revive's `argument-limit` rule flags more than five.
- Prefer a type to an explanation. `time.Duration` instead of `timeoutSecs int`, an enum type instead of a string whose values a comment lists, and `OrderRef` instead of three strings all say in the code what a comment would say beside it.
- Extract a function when its name explains a concept, such as `cancelOrderKey`. Inline one whose name says less than its body, and do not split a function only to shorten it.
- Keep a use case's steps in one function you can read top to bottom. Helpers live next to their only caller.
- **Wiring is flat.** Build each dependency on its own line and name it. `with(serve(app(cfg), x), y)` hides what exists and in what order; a list of components does not.
- **At most one closure inside a function.** A second level means the inner one is a method or a function with a name.
- **One retry rule per loop.** A loop that waits one way for this error, another for that one and a third after a while is several functions that no one can hold together.
- Lines stay under 120 characters (lll). A line that needs more is doing several things: name the parts.

## Comments

Write none by default. Before you write a comment, try to make it unnecessary: rename, extract a named function or variable, introduce a type or a constant, or move the rule into a test whose name states it. Write a comment only for what the code cannot say:

| A comment for | Example |
|---|---|
| **Why**: a decision, or a constraint from outside the code, such as the database's precision, a vendor's behavior, a regulation or a bug in a dependency | `// PostgreSQL keeps microseconds: truncate, or a replay's timestamps would not compare equal.` |
| **A guarantee** that callers rely on and the signature cannot show: atomicity, ordering, what a replay returns, concurrency safety, ownership. Mostly on outbound ports and the exported API of shared modules | `// UpdateOrder claims the key, locks the order and runs update in one transaction. A replay returns the recorded outcome without calling update.` |
| **A hazard**: what breaks, silently, if someone changes this | `// Stored as is: renaming a value breaks the rows that hold it.` |
| **A pointer** to the record of a long reason | `// The snapshot refuses a lower revision: docs/adr/0002.` |

Never write a comment that:

- restates the name or the signature: `// ID returns the ID.`, `// UpdateTerminal implements repository.TerminalRepository.`, `// Options holds the options.`;
- labels each step of a function: steps that need labels are functions;
- narrates the change or its history (`// now uses X`, `// added for ticket 123`), which belongs in the commit message;
- keeps commented-out code.

Pruning is not deleting. When you remove comments from existing code, sort each one first: delete the ones that restate the code, and move each reason, guarantee or hazard into a name, a type, a constant or a test whose name states it. Keep it as a comment only where none of those can hold it. Stripping every comment loses knowledge that cost someone a bug or an outage to learn, such as which lock covers which rows, or why a stored value must never be renamed.

Doc comments are not required on exported names, and packages need no package comment. The lint configuration keeps revive's `exported` rule only for stutter and turns off staticcheck's ST1000 ([testing](testing.md#lint-configuration)). When an exported name does have a comment, it starts with the name, as Go's `go doc` expects (staticcheck ST1020 to ST1022).

A published contract is read by callers who never see the Go code. A `.proto` has no comments, so name each element to need none: units in field names (`amount_minor`, `ttl_seconds`), enum values that name a state, a request and a response per RPC. What a caller needs and a name cannot say, such as behavior on retry, permissions, errors, formats, limits and what an unknown value means, goes in the RPC guide of the service's API page, where a test checks that every RPC, field and enum value is described ([grpc](grpc.md#proto-rules)). OpenAPI and AsyncAPI keep their `description` fields, because renderers show them to callers. Generated code keeps its generator's comments. An existing repository whose protos have comments keeps them until someone asks for them to go; then sort them as above, and move what they say into the guide before deleting them.

Comments end up rare, and how many depends on the service, not on its size. The examples keep between one comment line in six lines of code and one in nine. Most of those lines are in `notifications`, whose delivery guarantees rest on details that no name can carry: guarantees on ports, reasons beside a decision, and hazards on stored values. A service with plain rules needs fewer.

`example/orders/internal/service/order.go`

```go
	ref := repository.OrderRef{TenantID: cmd.TenantID, CustomerID: cmd.CustomerID, OrderID: cmd.OrderID}
	// The status rule runs inside the repository transaction, after the key
	// is claimed: a replay must get the recorded result even though the
	// order is no longer PLACED.
	out, err := s.repo.UpdateOrder(ctx, cancelOrderKey(cmd), ref, func(o *domain.Order) error {
		return o.MoveTo(domain.OrderCancelled)
	})
```

The names say what happens. The comment says why the rule runs where it does, which no name could.

## Before and after

A flag parameter and a comment that explains it:

```go
// formatAmount formats the amount; if withCurrency is true it appends the
// currency code.
func formatAmount(amountMinor int64, currency string, withCurrency bool) string

label := formatAmount(total, "EUR", true)
```

The call site cannot be read without the comment. Two functions need none:

```go
func formatAmount(amountMinor int64) string
func formatAmountWithCurrency(amountMinor int64, currency string) string

label := formatAmountWithCurrency(total, "EUR")
```

Strings a caller can swap:

```go
func lockOrder(ctx context.Context, tx pgx.Tx, tenantID, customerID, orderID string) (*domain.Order, error)

o, err := lockOrder(ctx, tx, cmd.CustomerID, cmd.TenantID, cmd.OrderID) // compiles, and reads another tenant's order
```

A struct with named fields makes the mistake visible:

```go
func lockOrder(ctx context.Context, tx pgx.Tx, ref repository.OrderRef) (*domain.Order, error)

o, err := lockOrder(ctx, tx, repository.OrderRef{TenantID: cmd.TenantID, CustomerID: cmd.CustomerID, OrderID: cmd.OrderID})
```

A comment standing in for a name:

```go
// Keep only the first 22 characters of the digest: they fit the page token.
binding := digest(parts...)[:22]
```

A constant carries the number and the reason:

```go
const pageTokenBindingChars = 22

binding := digest(parts...)[:pageTokenBindingChars]
```

## Review

1. Read each changed function with its comments hidden. Can you tell what it does and what each call does, without opening another file? If not, rename or restructure before you add a comment.
2. Each remaining comment says why, a guarantee or a hazard. Delete the ones that restate the code, label steps or narrate history.
3. No boolean flag parameters, no more than five parameters, no run of same-typed parameters that a caller could swap, no unnamed magic numbers.
4. Short names live in short scopes, each name means one thing in its file, and conventional names keep their convention.
5. `golangci-lint run` passes, with the readability rules of [testing](testing.md#lint-configuration): line length, nesting and complexity included.
6. The words are the field's words. A newcomer should not need a translation list.
