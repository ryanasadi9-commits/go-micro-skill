# Testing, lint and CI

What to test at each layer, the patterns the examples use, the cases to cover for each capability a service has, the CI steps and the lint configuration. The requirements hold with any technology; the patterns show them with the examples' technologies, and a service built on others tests the same things with that technology's tools. `// ...` marks omitted lines.

Contents: [where tests live](#where-tests-live) · [what to test where](#what-to-test-where) · [patterns](#patterns): [policy coverage](#every-registered-method-has-a-policy), [the real server in memory](#the-real-server-in-memory), [PostgreSQL on a fresh schema](#postgresql-on-a-fresh-schema), [races](#races-are-tests-too), [one contract suite per port](#one-contract-suite-per-port), [docs that fail when they drift](#docs-that-fail-when-they-drift), [time without sleeping](#time-without-sleeping) · [cases to cover](#cases-to-cover) · [load and latency targets](#load-and-latency-targets) · [CI](#ci) · [lint configuration](#lint-configuration)

## Where tests live

Each package's tests are in a `test/` folder beside its files, so a directory lists what the service does and its tests are one step away:

```
internal/adapter/inbound/httpapi/
├── order.go
├── server.go
└── test/
    ├── openapi_test.go     # package httpapi_test
    └── server_test.go
```

- The files keep the `_test.go` suffix, and their package is the tested package's name with `_test`. `go test ./...` finds them like any others.
- A test there sees only what the package exports. That is the intent: it tests what a caller can use. Export a name for a test only when it is a behavior the package can honestly offer, such as a clock or a limit passed in, never a setter that exists to reach inside.
- A clock, an ID generator or a random source is a constructor parameter, so no test needs to overwrite a private field (`service.NewNotificationService(deliveries, mail, limits, now)`).
- `go test -cover` counts only the package under test, which is the empty one here. Measure with `go test -coverpkg=./... ./...`.
- A helper that several test folders share is a package of its own, named for what it gives tests: `pkg/pgtest`, `pkg/natstest`, `repositorytest`. The lint configuration keeps these out of production code.

## What to test where

| Layer | Test with | Example |
|---|---|---|
| `domain` | table tests | `orders/internal/domain/test/order_test.go` |
| `service` | fakes of the outbound ports | `orders/internal/service/test/order_test.go`, `notifications/internal/service/test/notification_test.go` |
| a request-and-response transport | the real server in process: gRPC over `bufconn`; HTTP through its handler, with a real listener for draining | `orders/internal/adapter/inbound/grpcapi/test/server_test.go`, `orders/internal/adapter/inbound/httpapi/test/server_test.go` |
| a consumer | the loop on a real or embedded broker; the adapter's decoding as a function | `notifications/pkg/jetconsumer/test/consumer_test.go`, `notifications/internal/adapter/inbound/consumer/test/consumer_test.go` |
| access control | tokens signed with keys generated in the test | `orders/pkg/auth/test/jwt_test.go` |
| `application` | startup against stand-ins for the outside, such as an `httptest` key server or an embedded broker | `orders/internal/application/test/auth_docs_test.go`, `notifications/internal/application/test/app_test.go` |
| a store adapter | the real engine, with any schema applied | `orders/internal/adapter/outbound/postgres/test/postgres_test.go`, `notifications/internal/adapter/outbound/natskv/test/delivery_test.go` |
| a remote API's client | an `httptest` server that plays the provider, failures included | `notifications/pkg/mailapi/test/client_test.go` |
| `configs` | environment set with `t.Setenv` | `orders/configs/test/config_test.go` |
| every implementation of an outbound port | the port's contract suite, run by each adapter's test and by the fake | `orders/internal/port/outbound/repository/repositorytest/contract.go`, `notifications/internal/port/outbound/client/clienttest/contract.go` |
| the docs and the published contracts | drift tests in the `test/` folder of the code each fact comes from, with `common/doccheck` | `orders/internal/adapter/inbound/httpapi/test/openapi_test.go`, `notifications/internal/application/test/docs_test.go` |

The paths are under `example/`. For a technology without an embedded server, use a container (testcontainers-go, or a service in the CI job), an emulator or the provider's sandbox. When it is not configured, the test **fails** and says what to set; `go test -short` is how someone leaves it out on purpose. A test that skips by itself turns a missing database into a green build ([PostgreSQL on a fresh schema](#postgresql-on-a-fresh-schema)).

Every outbound port has a fake, so that the service's tests need no database, broker or network and run in a second. Fakes are small structs. Don't generate mocks for ports this small: a fake that records its calls is clearer. A fake of a port with real guarantees, such as a repository, passes the port's contract suite too, so a test that uses it relies only on what the real adapter does.

## Patterns

### Every registered method has a policy

`example/orders/internal/adapter/inbound/grpcapi/test/server_test.go`

```go
func TestEveryRegisteredMethodHasAPolicy(t *testing.T) {
	s := grpcapi.NewServer(testConfig, config.Shutdown{}, fakeVerifier{}, &fakeOrders{})
	policies := grpcapi.Policies()
	registered := map[string]bool{}
	for service, info := range s.Info() {
		for _, m := range info.Methods {
			method := "/" + service + "/" + m.Name
			registered[method] = true
			if _, ok := policies[method]; !ok {
				t.Errorf("%s has no access policy", method)
			}
		}
	}
	for method := range policies {
		if !registered[method] {
			t.Errorf("policy for unregistered method %s", method)
		}
	}
}
```

The test fails when the contract gains an RPC, when a dependency upgrade adds a method to a registered service, and when a policy outlives its method. A second test registers reflection without a policy and checks that calling it fails with Internal.

### The real server, in memory

`example/orders/internal/adapter/inbound/grpcapi/test/server_test.go`

```go
func startWith(t *testing.T, cfg grpcserver.Config, shutdown config.Shutdown) *harness {
	t.Helper()
	h := &harness{orders: &fakeOrders{started: make(chan struct{})}}
	s := grpcapi.NewServer(cfg, shutdown, fakeVerifier{}, h.orders)
	h.server = s
	lis := bufconn.Listen(1 << 20)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, lis) }()
	h.cancel, h.wait = cancel, sync.OnceValue(func() error { return <-done })

	conn, err := grpc.NewClient("passthrough:///bufconn",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	h.conn = conn
	h.client = ordersv1.NewOrderServiceClient(conn)
	h.health = healthpb.NewHealthClient(conn)
	t.Cleanup(func() {
		h.cancel()
		_ = conn.Close()
		_ = h.wait()
	})
	return h
}
```

- Testing through the real server exercises the interceptor chain, which is where authentication, deadlines, recovery and error mapping live. Calling handler methods directly would skip all of it.
- Tests that capture logs swap `slog.Default()` and restore it in `t.Cleanup`, so they must not call `t.Parallel()`.

### PostgreSQL on a fresh schema

`example/orders/pkg/pgtest/pgtest.go`

```go
// New returns a pool on a new schema with every *.up.sql file of migrations, a
// directory relative to the module's root, applied in order. The schema is
// dropped when the test ends.
//
// DB_TEST_URL names a database that the tests may write to. Without it the
// test fails, so a green run never hides database tests that did not run; go
// test -short leaves them out openly.
func New(t testing.TB, migrations string) *pgxpool.Pool {
	t.Helper()
	raw := os.Getenv("DB_TEST_URL")
	if raw == "" {
		if testing.Short() {
			t.Skip("skipped by -short: needs PostgreSQL")
		}
		t.Fatal("set DB_TEST_URL to a PostgreSQL the tests may write to, or run go test -short")
	}
	schema := createSchema(t, raw, filepath.Join(doccheck.Root(t), filepath.FromSlash(migrations)))
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema) // pgx sends unknown URL parameters as runtime parameters
	u.RawQuery = q.Encode()
	pool, err := pgdb.NewPool(t.Context(), pgdb.Options{
		URL:              config.Secret(u.String()),
		ConnectTimeout:   5 * time.Second,
		StatementTimeout: 5 * time.Second,
		LockTimeout:      500 * time.Millisecond,
		IdleInTxTimeout:  10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}
// ...
	schema := "test_" + strings.ToLower(rand.Text())
	script := "CREATE SCHEMA " + schema + "; SET search_path TO " + schema + ";\n"
	for _, f := range files { // Glob returns them in name order, which is migration order
		up, err := fs.ReadFile(os.DirFS(filepath.Dir(f)), filepath.Base(f))
		if err != nil {
			t.Fatal(err)
		}
		script += string(up) + "\n"
	}
	// Without arguments, Exec uses the simple protocol, which runs a whole
	// script in one call.
	if _, err := admin.Exec(t.Context(), script); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })
```

- Each test gets its own schema built from the real migration files, so tests are independent and the migrations are tested on every run.
- Without `DB_TEST_URL` the test fails. With `t.Skip` there, a CI job that lost its database stays green and no one notices that the storage rules were never run.
- The tests go through `pgdb.NewPool`, so they also check that the session limits are in force.
- Run them against the PostgreSQL major version you deploy. In CI, start it as a service container and set `DB_TEST_URL`.

### Races are tests too

`example/orders/internal/port/outbound/repository/repositorytest/contract.go`

```go
	results := make([]repository.OrderOutcome, n)
	failures := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { results[i], failures[i] = repo.PlaceOrder(t.Context(), "t1", key, created(orders[i])) })
	}
	wg.Wait()
```

Then assert on what was committed (one stored order) as well as on what was returned (one order ID for every caller). The race is part of the port's contract suite, so every implementation of the port runs it.

### One contract suite per port

`example/orders/internal/port/outbound/repository/repositorytest/contract.go`

```go
// OrderRepository runs the port's contract suite. Each subtest asks newRepo for
// an empty repository of its own.
func OrderRepository(t *testing.T, newRepo func(t *testing.T) repository.OrderRepository) {
	t.Run("concurrent attempts with one key create one order", func(t *testing.T) {
```

`example/orders/internal/adapter/outbound/postgres/test/postgres_test.go`

```go
// The port's contract: the same suite runs against Memory, which the
// documented examples use, so both implementations behave alike.
func TestOrderRepositoryContract(t *testing.T) {
	repositorytest.OrderRepository(t, func(t *testing.T) repository.OrderRepository {
		return postgres.NewOrderRepository(testDB(t))
	})
}
```

- The suite states the guarantees that the port documents as tests: atomic claims, replays, reuse detection and owner scope for `OrderRepository`; one message per notification, refusals and outages for `MailClient`. An implementation is correct when it passes them. Tests of the adapter's own mechanism, such as PostgreSQL's lock timeout, stay in the adapter's test file.
- It lives next to the port, in a package of its own (`repositorytest`, `clienttest`), so each adapter's test can call it. The package may also hold an in-memory implementation that passes it, for the service and docs tests (`repositorytest.Memory`). The depguard rule `test-helpers` keeps both out of production code.
- A remote client's suite takes a `Provider`, the provider's side of the test, so each adapter brings a stub of its own provider's API: `notifications/internal/adapter/outbound/mailclient/test/client_test.go`.
- A new implementation needs its adapter, wiring, configuration and one test that calls the suite. A guarantee that changes changes the port, the suite and every implementation in one change ([maintainability](maintainability.md#ports-and-contract-suites)).

### Docs that fail when they drift

A drift test reads a fact from the docs or a contract and compares it with the code it describes: the routes and permissions in `api/openapi.yaml` with the route table, the RPC guide with the generated descriptors (RPCs, fields, enum values), the reasons table with every `errs.New`, the configuration table with `configs`, a documented example by sending it to the real handler. It sits next to the code the fact comes from, and its failure names the page to update. [documentation](documentation.md#keep-the-docs-true) lists the checks and the validators for schemas, diagrams and links.

### Time without sleeping

`example/orders/pkg/pgdb/test/pgdb_test.go`

```go
func TestBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now() // the bubble's fake clock: no real waiting
		if err := pgdb.Backoff(t.Context(), 3); err != nil {
			t.Fatal(err)
		}
		if waited := time.Since(start); waited >= 150*time.Millisecond {
			t.Fatalf("waited %v, want under 150ms", waited)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if err := pgdb.Backoff(ctx, 3); !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
	})
}
```

Inside a `testing/synctest` bubble, time advances only when every goroutine in it is durably blocked, so timers fire at once and deterministically. A goroutine waiting on real network I/O is never durably blocked, so tests over real connections, such as the HTTP drain test, use short real timeouts instead.

## Cases to cover

Each bullet applies where the service has that capability.

- **Inputs**: each limit at its maximum and one past it, empty values, disallowed characters (a NUL byte, invalid UTF-8, a space), count limits. Cover every identifier the caller sends, including IDs in paths and token claims, not only the body.
- **Protected entry points**: no credentials, forged or expired credentials, the wrong tenant or owner, a missing permission, a verifier outage. Authorization must also run on replays.
- **Token verification**: expiry, issuer, audience, signatures by other keys, `alg: none`, and HMAC keyed with the public key (algorithm confusion).
- **Error mapping**: every kind's code or status, reason and message. Internal errors hide their text from callers and keep it in the logs.
- **Deadlines**: an earlier caller deadline wins, and a later one is capped at the server's budget.
- **Logs**: server errors carry their text and the request ID. Panic values, secrets and IDs in paths never appear.
- **Storage**: concurrent identical requests, a key reused for a different request, a rollback followed by a retry, a replay after the state changed, a replay after a release tightened a rule, competing updates, the store's timeouts (lock and statement timeouts in PostgreSQL), cross-tenant references.
- **Lifecycle**: startup fails and unwinds when a dependency is missing, health and readiness follow serving and draining, and a drain that runs out of time cancels the rest and fails the exit.
- **Workers**: a crash between commit and acknowledgment, duplicate and reordered events, lease expiry, shutdown during processing.
- **Remote calls**: a timeout after the provider accepted the request. Streams: slow readers, disconnects, cancellation, drains and resuming ([streaming](streaming.md) lists the tests).

## Load and latency targets

When a design, ticket or SLO states a rate or a latency, measure the service against it before anyone relies on it. Functional tests cannot show it: queueing, pool limits, lock contention and the store's own costs appear only under load.

- **What runs.** The real binary, store, schema and indexes, with a data size close to production, real credentials and the real transport. Token verification, TLS and serialization cost CPU on every call, so leave them in. Fake only services outside the system, and give the fakes their expected latency.
- **Rates.** Run each hot operation at the stated peak, then above it until it misses a target, to find the ceiling and the margin. Hold each rate long enough for pools, caches and the store's background work to settle: seconds to compare two builds, minutes or more for a figure others will rely on.
- **Open loop.** Send requests on a schedule and measure each from its scheduled start. A closed loop, where each worker waits for an answer before sending the next request, slows down with the service and hides the queueing that callers would see.
- **What to report.** For each operation and rate: the achieved rate, p50, p99, p99.9 and max, the errors by kind, and the target. Name the environment (CPUs, where the load generator and the store ran, network, TLS, data size, run length). Numbers from one machine over loopback are a best case for latency, not a production figure.
- **The ceiling and its limit.** Say what stopped it: CPU, the connection pool, a lock or a row that every write updates, the store's commit flush, a remote dependency. Each moves differently with replicas: CPU scales out, one hot row does not ([postgres](postgres.md#concurrency-control)).
- **Reads and writes together.** Run the mix the design expects, because writes hold locks and connections that reads also need.
- **Outages.** Where the design promises behavior while a dependency is down, such as serving from a snapshot, stop the dependency under load and check the latency, the errors callers get and the log levels.
- **Tools and when.** A load generator for the protocol, such as ghz for gRPC or vegeta and k6 for HTTP, or a short Go program for a flow they cannot drive, such as one that seeds state or carries versions between calls. Run it before a release that changes the hot path or the target, not on every commit, and record the results beside the design with the date, the commit and the environment.

A target that was not measured is reported as not measured, with what would measure it.

## CI

A CI run must build what the developer built. What fixes each version:

| What | Fixed by | Note |
|---|---|---|
| Dependency versions | the `require` lines in `go.mod` | Minimal version selection builds with exactly the listed versions, and nothing floats to a newer release. Since Go 1.17, a tidy `go.mod` lists every module in the build. |
| Dependency content | `go.sum` | Checksums, not versions. The go command refuses a download that does not match, and checks new ones against the checksum database. Commit it. |
| Language version | the `go` line | A minimum. Go 1.21 and newer refuse a module that needs a newer Go, or download one under the default `GOTOOLCHAIN=auto`. Any newer toolchain builds it. |
| Toolchain | `GOTOOLCHAIN` in CI | The `toolchain` line is a minimum too: a newer installed Go still wins. Pin the exact version in CI, such as `GOTOOLCHAIN=go1.27.5`, or install it and set `GOTOOLCHAIN=local`. |
| Generators | `tool` directives with their `require` lines | `go tool protoc-gen-go` runs the version that `go.mod` selects. |
| golangci-lint, buf, govulncheck | an exact version in the CI file | A pinned release binary, or `go run golang.org/x/vuln/cmd/govulncheck@v1.11.0`. Never `@latest`. |

Builds use `-mod=readonly` by default, so CI fails rather than edit `go.mod`. Review every `go.mod` and `go.sum` change. If CI restores a cached module directory, also run `go mod verify`. Then run:

```bash
go mod tidy -diff
```

```bash
go build ./...
```

```bash
go vet ./...
```

```bash
golangci-lint run
```

```bash
go test -race -coverpkg=./... ./...
```

```bash
govulncheck ./...
```

- `golangci-lint run` also checks formatting (gofmt, goimports) and the import rules (depguard).
- Run the tests that need real infrastructure in the same job, with it provided (for `orders`, PostgreSQL and `DB_TEST_URL`). Never pass `-short` there.
- In a repository with several modules, run these steps in each changed module and in every module that depends on a changed shared one.
- For protobuf contracts, run `buf lint`, run `buf breaking` against the last release, regenerate, and fail on `git diff --exit-code gen/`. Other contract formats get their own lint and breaking-change checks.
- Validate the documentation with the tools [documentation](documentation.md#validate-what-tools-can-check) lists: the OpenAPI or AsyncAPI document, every Mermaid diagram and every relative link. The drift tests already run with `go test`.
- For services with data, test a fresh setup, an upgrade from the previous release's schema, and both releases running against the same schema.
- Report checks that failed or were skipped as they are.

## Lint configuration

A repository has **one** `.golangci.yml`, at its root. golangci-lint finds it from any module or folder below, so a new service gets the rules by existing, and no copy drifts. The layer rules name each service's paths, and each service has a test that fails when a rule does not name it (`doccheck.LintCoversService`):

`example/.golangci.yml`

```yaml
linters:
  default: standard # errcheck, govet, ineffassign, staticcheck, unused
  enable:
    - bodyclose
    - depguard
    - errname
    - errorlint
    - exhaustive
    - forbidigo
    - gocognit
    - gosec
    - lll
    - nestif
    - nilnil
    - noctx
    - nolintlint
    - protogetter
    - recvcheck
    - revive
    - sloglint
# ...
        service:
          list-mode: strict
          files: ["**/internal/service/**", "!$test"]
          allow:
            - $gostd
            - github.com/yourorg/common/errs
            - github.com/yourorg/orders/internal/domain
            - github.com/yourorg/thumbnails/internal/domain
            - github.com/yourorg/notifications/internal/domain
            - github.com/yourorg/orders/internal/port
            - github.com/yourorg/thumbnails/internal/port
            - github.com/yourorg/notifications/internal/port
            # A pkg package may be listed here only if it does no I/O.
            - github.com/yourorg/thumbnails/pkg/imaging
# ...
        pkg-knows-no-service:
          list-mode: lax
          files: ["**/pkg/**", "!$test"]
          deny:
            - pkg: github.com/yourorg/orders/internal
              desc: pkg code would work in any service, so it takes what it needs as parameters
# ...
    lll:
      line-length: 120
    gocognit:
      min-complexity: 20
    nestif:
      min-complexity: 4
# ...
      - path: (^|/)cmd/
        linters: [forbidigo]
        text: os\.Exit
      # A contract suite or a table of subtests is flat to read, although the
      # counter adds up every closure in it.
      - path: (_test\.go|repositorytest/|clienttest/)
        linters: [gocognit, nestif]
```

| Linter | Rule it enforces |
|---|---|
| depguard | Every row of the layer table in SKILL.md §4, except `application` never importing `cmd`, which the compiler enforces. Each rule was checked by planting violations. `pkg-knows-no-service` keeps `pkg/` free of `internal/`, `configs` and `cmd`. The `test-helpers` rule keeps contract suites, test brokers and schemas, and `doccheck` out of production code. |
| lll, nestif, gocognit | Lines of at most 120 characters, shallow nesting, functions a reader can hold in their head. Tests and contract suites are exempt from the two complexity rules, where each subtest is flat although the count adds them up. |
| revive | Go naming (initialisms, `ErrX`, receivers, no stutter), readable calls (no boolean flag parameters, at most five parameters, no names that differ only in case or hide a builtin), `ctx` first, early returns. `exported` is kept for its stutter check only: comments are not required ([readable-code](readable-code.md#comments)). Generated code is exempt (`generated: lax`). |
| staticcheck | Everything except ST1000, which asks every package for a comment. ST1020 to ST1022 still check that a comment on an exported name starts with the name. |
| errorlint | `errors.Is` and `errors.As` instead of `==` and type assertions on errors |
| nilnil | No `return nil, nil`: absence is an error |
| recvcheck | One receiver kind per type |
| noctx, bodyclose | Network calls take a ctx; response bodies are closed |
| gosec | Common security mistakes. Suppress a finding only on its line, with a reason. |
| forbidigo | Logging only through slog; only `main` exits |
| protogetter | Proto fields are read through nil-safe getters. Only for services that use protobuf: `thumbnails` and `notifications` leave it out. |
| errname | `Err` prefix for sentinel errors, `Error` suffix for error types |
| exhaustive | Every enum `switch` handles every value or has a `default` |
| nolintlint | Every suppression names its linter and gives a reason |
| sloglint | Consistent slog arguments |

The rules for `domain`, the ports and `service` are strict allow lists, so a driver or vendor library cannot reach them without failing the lint. A `pkg/` package is on the `service` list only when it does no I/O, as `thumbnails/pkg/imaging` does. The inbound-adapters rule is a deny list, which names `pgx` and `nats.go` because the examples use PostgreSQL and NATS. Name the drivers of the stores and remote services you choose, unless an inbound adapter of that technology uses them ([adapters](adapters.md#adding-an-adapter)).

Replace the `github.com/yourorg/...` paths with your modules'. golangci-lint must be built with a Go version at least as new as your `go.mod`. Install a pinned release binary in CI rather than running it through `go tool`, so its dependencies stay out of yours.
