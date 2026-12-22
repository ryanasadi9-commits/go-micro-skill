# Shared modules

Read this when a service uses or changes code or contracts that other services share. Services share two modules: `common` for technical building blocks and `contracts` for API schemas and generated code. The example's contracts are protobuf; OpenAPI, AsyncAPI, Avro or JSON Schema files live there under the same rules. A service that publishes no contract, such as `example/thumbnails`, does not import `contracts`. `// ...` marks omitted lines.

```
github.com/yourorg/common      errs, config, httpserver, panics, doccheck (tests only)
          ▲
          │ imported where needed
          │
orders    users    billing    notifications    ...
          │
          │ imports the generated packages it serves or calls
          ▼
github.com/yourorg/contracts   proto/ and gen/
```

- **common** holds the technical building blocks that two or more services use. Each service pins a version and gets fixes when it upgrades. Code that one service uses stays in that service's `pkg/` until a second one needs it ([maintainability](maintainability.md#shared-code-pkg-and-common)).
- **contracts** holds published schemas and the code generated from them. Clients and servers may run different versions, so compatibility is tested.
- Each service owns its business rules, entities, validation and storage. Similar shapes in two services evolve independently. Extract shared code only when its meaning, ownership and compatibility policy are genuinely shared.
- There is no shared lifecycle package. Components expose `Run(ctx)`, and each application declares the small interface it needs ([service-template](service-template.md)).
- There are no logging or tracing wrappers. `log/slog` and the platform's telemetry API, such as OpenTelemetry, already are the interfaces. A shared package MAY hold their setup, such as exporters and resource attributes.
- Ownership and release practice for shared modules is in [operations](../operations.md).

## common/errs

`example/common/errs/errs.go`

```go
// Kind tells inbound adapters how to report an error. Kinds never leave the
// process, so iota is fine: callers see the reason string instead.
type Kind uint8

const (
	Internal           Kind = iota // unknown failure or broken invariant (the zero value)
	Invalid                        // the input is wrong: fix it before retrying
	NotFound                       // absent, or outside the caller's visibility
	FailedPrecondition             // the current state forbids the operation
	Conflict                       // concurrent change: reload, then retry the whole operation
	AlreadyExists                  // the business identity is already taken
	Unavailable                    // transient: the same request may succeed later
	ResourceExhausted              // a limit or quota for this caller is used up: retry later, more slowly
)

// Error is an immutable business error. Declare each one once, as a package
// variable, and compare with errors.Is. Its fields are unexported so no one
// can modify a shared value; to add context, wrap it:
// fmt.Errorf("cancel order: %w", err).
type Error struct {
	kind    Kind
	reason  string
	message string
}

// New returns a business error. Reason is a stable UPPER_SNAKE identifier
// that clients may branch on: never rename or reuse one. Message is shown to
// callers: lowercase, no trailing period, never user input.
func New(kind Kind, reason, message string) *Error {
	return &Error{kind: kind, reason: reason, message: message}
}

// Error returns the message, which is safe to show to callers.
func (e *Error) Error() string { return e.message }

func (e *Error) Kind() Kind { return e.kind }

func (e *Error) Reason() string { return e.reason }

// Classifications that outbound adapters put in front of infrastructure
// failures: fmt.Errorf("%w: %w", errs.ErrUnavailable, err). Putting the
// classification first makes errors.As find it before anything inside err.
var (
	ErrUnavailable = New(Unavailable, "UNAVAILABLE", "temporarily unavailable, retry later")
	ErrConflict    = New(Conflict, "CONCURRENT_UPDATE", "conflicting concurrent request, retry")
)
```

- An `Error` has no cause field. Shared values cannot carry per-request data, and wrapping adds context without touching them.
- The kind decides the transport status. The reason is the published identifier. The message is the only text a caller sees.
- `Internal` is the zero value, so a forgotten kind fails safe.

## common/config

`example/common/config/config.go`

```go
// Load fills the exported fields of the struct that target points to.
//
//   - A field tagged `env:"NAME"` gets the first non-empty value any provider
//     has for NAME. An empty value counts as unset; unset fields keep their
//     value, so the caller applies defaults and required checks afterwards.
//   - Supported field types: string (and named string types such as Secret),
//     bool, signed and unsigned integers, floats and time.Duration ("5s").
//     A tag on any other type is an error, never silently skipped.
//   - Untagged struct fields are loaded recursively.
//
// Errors name the key, never the value, so they are safe to log.
func Load(target any, providers ...Provider) error {
```

`example/common/config/secret.go`

```go
// Secret holds a credential, such as a password or a connection string that
// contains one. Every printing path shows [REDACTED]: slog attributes
// (LogValue), fmt verbs including %v inside structs (String, GoString), and
// JSON or text encoding (MarshalJSON, MarshalText). Call Reveal only where
// the value is used.
type Secret string

const redacted = "[REDACTED]"

func (s Secret) Reveal() string { return string(s) }

func (Secret) String() string { return redacted }

func (Secret) GoString() string { return redacted }

func (Secret) LogValue() slog.Value { return slog.StringValue(redacted) }

func (Secret) MarshalJSON() ([]byte, error) { return []byte(`"` + redacted + `"`), nil }

func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }
```

- `LogValue` alone is not enough. It covers a `Secret` logged directly, but not one inside a struct: slog's JSON handler marshals the struct, and its text handler formats it with fmt. The tests cover every fmt verb, JSON, and both slog handlers, directly and nested.
- Providers other than the environment, such as a secret store, implement `Provider`. The first provider with a value wins.

## common/httpserver and common/panics

Two of the examples serve HTTP, and the server they would each have written is one package: routes from a table, JSON error responses with the `google.rpc` mapping, panic recovery, a deadline per request, readiness and a graceful drain ([http](http.md)). A service passes its routes and, if it has errors of its own, a `Responder`. It is opt-in and small: a service that needs something else writes its own server and keeps the rest.

`panics.Log` logs a recovered panic with its type and stack, and its value only when it is a `runtime.Error`. The HTTP server, the gRPC server and the consumer all call it, so the rule about what a panic may reveal has one place.

## common/doccheck

`doccheck` reads a service's documentation for the tests that compare it with the code: Markdown sections, headings, tables, code spans and fenced blocks; YAML contracts; HTTP exchanges written as pairs of `http` blocks, which `Replay` sends through a handler; and the error reasons and constants that the module's Go code declares. Its `Errorf` adds the hint every such failure needs: update the documentation and the code together. [documentation](documentation.md#keep-the-docs-true) shows the tests that use it.

`example/common/doccheck/code.go`

```go
// Reasons returns every reason that the module's non-test code declares
// with errs.New, and every classification of package errs, such as
// errs.ErrUnavailable, that it uses, including those of the packages it
// imports from locally replaced modules. The kind and the reason of an errs.New
// call must be written out, as in errs.New(errs.Invalid, "INVALID_SKU", ...):
// a reason built at run time cannot be checked, so it fails the test.
func Reasons(t testing.TB) []Reason {
```

- Only tests import it. Each service's depguard rule `test-helpers` denies it to non-test files ([testing](testing.md#lint-configuration)).
- It parses the little the checks need, not all of Markdown or YAML: a heading is a line that starts with `#`, and a table is the first one in a section. A check that needs more belongs in the service's own test.

## contracts

```
contracts/
├── buf.yaml
├── buf.gen.yaml
├── go.mod                       # module github.com/yourorg/contracts; pins the generators
├── proto/
│   ├── common/v1/common.proto   # RequestMeta, ResponseMeta
│   └── orders/v1/orders.proto
└── gen/                         # generated Go, committed, never edited
```

`example/contracts/buf.yaml`

```yaml
version: v2
modules:
  - path: proto
lint:
  use:
    - STANDARD
breaking:
  use:
    - FILE
```

`example/contracts/buf.gen.yaml`

```yaml
version: v2
plugins:
  - local: ["go", "tool", "protoc-gen-go"]
    out: gen
    opt: paths=source_relative
  - local: ["go", "tool", "protoc-gen-go-grpc"]
    out: gen
    opt: paths=source_relative
```

`example/contracts/go.mod`

```
tool (
	google.golang.org/grpc/cmd/protoc-gen-go-grpc
	google.golang.org/protobuf/cmd/protoc-gen-go
)
```

`example/contracts/proto/common/v1/common.proto`

```proto
message RequestMeta {
  string request_id = 1;
}
```

- The `tool` directives make the generators dependencies of the module, so their `require` lines fix the versions, and `go tool` runs exactly those on every machine and CI run.
- Generate and check with buf. Pin its version in CI, for example `go run github.com/bufbuild/buf/cmd/buf@v1.76.0`:

```bash
buf lint
```

```bash
buf generate
```

```bash
buf breaking --against '.git#branch=main'
```

- Imports are relative to the module root: `import "common/v1/common.proto";`. Each file sets `option go_package = "github.com/yourorg/contracts/gen/orders/v1;ordersv1";`.
- Commit `gen/` in the same change as the `.proto`. CI regenerates and fails if `git diff --exit-code gen/` finds a difference.
- `RequestMeta` carries correlation data only. Even where a legacy schema has caller or tenant fields, they never prove identity.
- A service's inbound adapter imports `gen/<service>/v1` to implement the server. Other services import the same package in their outbound client adapter. Generated types never reach ports or services. Don't add hand-written mirrors of generated types: adapters convert straight to commands.
- Proto design rules are in [grpc](grpc.md).

## Versions and local development

- Services require released versions of `common` and `contracts`. The example uses `replace` directives only because its modules are not published.
- For an unreleased change, work with a local `go.work` file, and never commit it or a `replace` directive.
- Upgrade one service at a time, and run its full test suite on the new version.
