# gRPC

Read this when the service serves or calls gRPC. It covers the server, access policies, error mapping and handlers from `example/orders/internal/adapter/inbound/grpcapi`, then outbound clients and proto rules. Another request-and-response transport needs the same pieces: an access table, an error mapping, deadlines, recovery and draining. `// ...` marks omitted lines.

Contents: [server](#server) · [access policies](#access-policies) · [recovery and deadlines](#recovery-and-deadlines) · [error mapping](#error-mapping) · [handlers](#handlers) · [outbound clients](#outbound-grpc-clients) · [proto rules](#proto-rules). Streams have their own reference, [streaming](streaming.md).

## Server

`example/orders/internal/adapter/inbound/grpcapi/server.go`

```go
// NewServer registers the API. Every call passes through, outermost first:
// error mapping and logging, panic recovery, the call deadline (unary only),
// deny-by-default authentication and, for streams, the drain.
func NewServer(cfg configs.GRPC, shutdown configs.Shutdown, verifier auth.Verifier, orders commands.OrderCommands) *Server {
	s := &Server{health: health.NewServer(), verifier: verifier, addr: cfg.Addr, shutdown: shutdown}
	s.draining, s.endStreams = context.WithCancel(context.Background())
	s.srv = grpc.NewServer(
		grpc.MaxRecvMsgSize(cfg.MaxRecvBytes),
		grpc.MaxConcurrentStreams(cfg.MaxStreamsPerConn), // the default is unlimited, and health Watch is a public stream
		grpc.KeepaliveParams(keepalive.ServerParameters{
			MaxConnectionAge:      cfg.MaxConnectionAge,      // spreads long-lived clients over new replicas
			MaxConnectionAgeGrace: cfg.MaxConnectionAgeGrace, // lets the calls in flight finish
		}),
		grpc.ChainUnaryInterceptor(unaryErrors, unaryRecover, unaryDeadline(cfg.CallTimeout), s.unaryAuth),
		grpc.ChainStreamInterceptor(streamErrors, streamRecover, s.streamAuth, s.streamDrain),
	)
	ordersv1.RegisterOrderServiceServer(s.srv, orderServer{orders: orders})
	healthpb.RegisterHealthServer(s.srv, s.health)
	s.health.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
	return s
}
// ...
func (s *Server) Serve(ctx context.Context, lis net.Listener) error {
	served := make(chan error, 1)
	go func() { served <- s.srv.Serve(lis) }()
	s.health.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)

	select {
	case err := <-served:
		return fmt.Errorf("grpc serve: %w", err)
	case <-ctx.Done():
	}

	s.health.Shutdown() // every service reports NOT_SERVING from now on
	time.Sleep(s.shutdown.DrainDelay)
	s.endStreams() // open streams, such as health Watch, end with Unavailable

	stopped := make(chan struct{})
	go func() {
		s.srv.GracefulStop()
		close(stopped)
	}()
	timer := time.NewTimer(s.shutdown.Timeout)
	defer timer.Stop()
	select {
	case <-stopped:
		return nil
	case <-timer.C:
		s.srv.Stop() // cancels the calls still running
		<-stopped
		return errors.New("grpc: graceful stop timed out, remaining calls were canceled")
	}
}
```

- The interceptor order matters. Error mapping is outermost, so it also sees recovered panics and authentication failures. The deadline comes before authentication, so verification is bounded too.
- `Run` listens with `net.ListenConfig` and blocks in `Serve` until ctx ends; tests call `Serve` with an in-memory listener. Health reports `NOT_SERVING` until serving starts and again from the moment draining starts.
- A drain that runs out of time cancels the remaining calls and returns an error, so the process exits with a failure.
- `GracefulStop` waits for streams too, so `Serve` ends them first. `endStreams` makes the `streamDrain` interceptor end each open stream with Unavailable, reason `SERVER_DRAINING`, logged at Info. Without it, one client holding a health `Watch` kept the drain waiting until `Timeout`, and the process exited with a failure.
- Set `MaxRecvMsgSize` from configuration (4 MiB by default here) and send limits where responses can grow.
- Set `MaxConcurrentStreams` and `MaxConnectionAge` too (100 streams and 30 minutes by default here). By default grpc-go accepts unlimited streams on one connection and never ages it out, and the health service's `Watch` is a public stream. Without an age, a client stays on the replicas that existed when it connected. The grace is at least `CallTimeout`, so calls in flight can finish.
- The example assumes the platform terminates TLS. Otherwise pass `grpc.Creds` with server credentials.
- Reflection is off by default. If you enable it, give its method a policy restricted to internal callers.
- Streams get no unary deadline. A streaming RPC needs the limits, lifetime and drain handling in [streaming](streaming.md).

## Access policies

`example/orders/internal/adapter/inbound/grpcapi/interceptors.go`

```go
// policies lists every RPC this server exposes. A method that is missing is
// denied, so a new RPC stays closed until someone gives it a rule. A test
// checks that every registered method has one.
var policies = map[string]policy{
	ordersv1.OrderService_PlaceOrder_FullMethodName:  {action: "orders.place"},
	ordersv1.OrderService_CancelOrder_FullMethodName: {action: "orders.cancel"},
	ordersv1.OrderService_GetOrder_FullMethodName:    {action: "orders.read"},
	healthpb.Health_Check_FullMethodName:             {public: true},
	healthpb.Health_List_FullMethodName:              {public: true},
	healthpb.Health_Watch_FullMethodName:             {public: true},
}
// ...
func (s *Server) authenticate(ctx context.Context, method string) (context.Context, error) {
	p, ok := policies[method]
	if !ok {
		return nil, errNoPolicy
	}
	if p.public {
		return ctx, nil
	}
	id, err := s.verifier.Verify(ctx, bearerToken(ctx), p.action)
	if err != nil {
		return nil, err
	}
	return auth.WithIdentity(ctx, id), nil
}
```

- One table names the rule for every method, and the unary and stream interceptors both enforce it. A method missing from the table is refused with Internal and logged at Error, because it is a server bug.
- Use the generated `..._FullMethodName` constants, never hand-written strings.
- Registered services you did not write count too. The health service has three methods (`Check`, `List`, `Watch`). A table written before grpc-go added `List` misses it, and the coverage test reports the gap.
- Handlers read the caller with `auth.FromContext`. Missing identity is a wiring bug and returns an internal error.
- `auth.Verifier` implementations deny on any failure. `ErrUnavailable` (for example, an introspection endpoint is down) maps to Unavailable, never to access.
- A verifier also checks the claims it hands on, because they become storage keys. The example's JWT verifier refuses a subject or tenant that is empty, longer than 255 bytes, invalid UTF-8 or holds control characters, so such a token gets Unauthenticated instead of a database error (`validClaim` in `auth/jwt.go`).
- Delegated actions, where someone acts on another person's behalf, need explicit permissions and separate actor and subject identities.

## Recovery and deadlines

`example/orders/internal/adapter/inbound/grpcapi/interceptors.go`

```go
// unaryDeadline caps every call at d. An earlier deadline from the caller
// still wins. It only stops work that honors ctx.
func unaryDeadline(d time.Duration) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		ctx, cancel := context.WithTimeout(ctx, d)
		defer cancel()
		return handler(ctx, req)
	}
}

func unaryRecover(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
	defer func() {
		if r := recover(); r != nil {
			logPanic(ctx, info.FullMethod, r)
			resp, err = nil, errPanic
		}
	}()
	return handler(ctx, req)
}
// ...
// logPanic logs the panic value only for runtime errors, because other values
// may hold request data.
func logPanic(ctx context.Context, method string, r any) {
	attrs := []any{"rpc", method, "panic_type", fmt.Sprintf("%T", r), "stack", string(debug.Stack())}
	if re, ok := r.(runtime.Error); ok {
		attrs = append(attrs, "panic", re.Error())
	}
	slog.ErrorContext(ctx, "handler panic", attrs...)
}
```

## Error mapping

`example/orders/internal/adapter/inbound/grpcapi/status.go`

```go
// unaryErrors is the outermost interceptor: it maps every error to a
// status and logs one line per failed call. Handlers return errors as they
// are.
func unaryErrors(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	start := time.Now()
	resp, err := handler(ctx, req)
	if err == nil {
		return resp, nil
	}
	st := toStatus(info.FullMethod, err)
	logFailure(ctx, failedCall{method: info.FullMethod, requestID: requestID(req), status: st, err: err, duration: time.Since(start)})
	return nil, st.Err()
}
// ...
// toStatus decides what a caller may learn from err. Business errors keep
// their message and carry their reason in ErrorInfo; everything unknown
// becomes a bare Internal.
func toStatus(method string, err error) *status.Status {
	// grpc-go's own services, such as health, return statuses on purpose:
	// theirs pass through. Any other status is treated like any other error,
	// so a downstream call's code and message never reach the caller.
	if strings.HasPrefix(method, "/grpc.") {
		if st, ok := status.FromError(err); ok {
			return st
		}
	}
	switch {
	case errors.Is(err, context.Canceled):
		return status.New(codes.Canceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return status.New(codes.DeadlineExceeded, "deadline exceeded")
	case errors.Is(err, auth.ErrUnauthenticated):
		return status.New(codes.Unauthenticated, "missing or invalid credentials")
	case errors.Is(err, auth.ErrPermissionDenied):
		return status.New(codes.PermissionDenied, "permission denied")
	case errors.Is(err, auth.ErrUnavailable):
		return status.New(codes.Unavailable, "authentication temporarily unavailable")
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Kind() == errs.Internal {
		return status.New(codes.Internal, "internal error")
	}
	st := status.New(grpcCode(e.Kind()), e.Error())
	if detailed, derr := st.WithDetails(&errdetails.ErrorInfo{Reason: e.Reason(), Domain: errorDomain}); derr == nil {
		return detailed
	}
	return st
}
```

- Handlers never build statuses. Only this interceptor maps errors, so the rules in SKILL.md §6 apply in one place.
- A status returned by your own code is treated like any other unknown error. This catches the common bug of returning a downstream service's error unchanged, which would forward its code (even Unauthenticated) and its message to your caller.
- The reason travels in `google.rpc.ErrorInfo`, with `Domain` set to a constant naming the service, here `orders.yourorg.com`. Clients read it like this:

`example/orders/internal/adapter/inbound/grpcapi/server_test.go`

```go
			var reason, domain string
			for _, d := range st.Details() {
				if info, ok := d.(*errdetails.ErrorInfo); ok {
					reason, domain = info.GetReason(), info.GetDomain()
				}
			}
```

## Handlers

`example/orders/internal/adapter/inbound/grpcapi/order.go`

```go
// orderServer embeds Unimplemented so that the build keeps working when the
// proto gains an RPC; the policy test then fails until the RPC has a rule.
type orderServer struct {
	ordersv1.UnimplementedOrderServiceServer
	orders commands.OrderCommands
}

func (s orderServer) PlaceOrder(ctx context.Context, req *ordersv1.PlaceOrderRequest) (*ordersv1.PlaceOrderResponse, error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return nil, errNoIdentity
	}
	res, err := s.orders.PlaceOrder(ctx, commands.PlaceOrderCommand{
		TenantID:       id.TenantID,
		CustomerID:     id.Subject,
		Items:          toCommandItems(req.GetItems()),
		IdempotencyKey: req.GetIdempotencyKey(),
	})
	if err != nil {
		return nil, err
	}
	return &ordersv1.PlaceOrderResponse{
		Meta:    responseMeta(req.GetMeta()),
		OrderId: res.OrderID,
		Status:  toProtoStatus(res.Status),
	}, nil
}
```

- Handlers translate and delegate: read the identity, build the command, call the port, build the response. They return errors unchanged.
- Read request fields through the generated getters, which are safe on nil messages. The protogetter linter enforces this.
- Embed `Unimplemented<Service>Server` by value (grpc-go checks this at registration). The build keeps compiling when the shared contract gains an RPC: the new method answers Unimplemented, and the policy test fails until it has a rule. If the contract and the service always change together and you want the compiler to demand every method, embed `Unsafe<Service>Server` instead.
- Map enums with an explicit `switch`, and map unknown values to `..._UNSPECIFIED`.
- Echo only a validated request ID (`responseMeta`). Generate fresh per-call metadata on every response, replays included.

## Outbound gRPC clients

- Create one `*grpc.ClientConn` per dependency in `application` with `grpc.NewClient`, and register `conn.Close` as a closer. The adapter package, such as `usersclient`, implements an outbound port and keeps generated types out of the service.
- Every call has a deadline: the caller's ctx, or a tighter per-call `context.WithTimeout`. grpc-go propagates the deadline to the server.
- Authenticate as this service (workload identity or service credentials). Forward the caller's credentials only when the downstream service expects delegation.
- Translate every error before returning it. The downstream status stays in the chain for the logs and never decides what your caller sees:

```go
// translate maps a failed call to the users service onto this service's
// errors. The downstream status stays in the chain, for logs only.
func translate(ctx context.Context, err error) error {
	if ctx.Err() != nil { // the caller's budget ran out, or the caller left
		return fmt.Errorf("users service: %w: %w", ctx.Err(), err)
	}
	switch status.Code(err) {
	case codes.NotFound:
		return fmt.Errorf("%w: %w", domain.ErrCustomerNotFound, err)
	case codes.Unavailable, codes.ResourceExhausted, codes.DeadlineExceeded:
		return fmt.Errorf("%w: %w", errs.ErrUnavailable, err)
	default:
		return fmt.Errorf("users service: %w", err)
	}
}
```

- Retry only idempotent methods or calls that carry an idempotency key. Use the client's service-config retry policy or one bounded loop with jittered backoff, and retry at one layer only.
- Don't hold a database transaction open across the call.

## Proto rules

Apply these to protobuf APIs. HTTP-only services document their routes, schemas, statuses and compatibility policy instead. Event producers version their event schemas and define ordering and delivery guarantees.

`example/contracts/proto/orders/v1/orders.proto`

```proto
// OrderService manages a customer's orders. Every RPC requires a bearer
// token. The tenant and customer come from the token, never from a request.
//
// Errors carry a google.rpc.ErrorInfo with domain "orders.yourorg.com" and
// a reason that clients branch on. The orders service's docs/api.md lists
// every reason, the permission of every RPC and the limits.
service OrderService {
  // PlaceOrder creates an order. A retry with the same idempotency_key and
  // the same items returns the original order ID and status. A different
  // request under the same key fails with INVALID_ARGUMENT, reason
  // IDEMPOTENCY_KEY_REUSED. Requires the permission orders.place.
  rpc PlaceOrder(PlaceOrderRequest) returns (PlaceOrderResponse);
// ...
// PlaceOrderRequest asks to create an order for the caller.
message PlaceOrderRequest {
  // Correlation data, echoed in the response.
  common.v1.RequestMeta meta = 1;
  // 1-100 items. Their order is kept and is part of the request identity.
  repeated OrderItem items = 2;
  // Client-generated, 1-128 bytes, one per intended order.
  string idempotency_key = 3;
}
```

- One package per major version: `proto/<service>/v1/<service>.proto`, package `<service>.v1`. Split a large API by area, one file and one `grpcapi/<service>.go` per service.
- In this contract, field 1 is `meta` and business fields start at 2. Credentials travel in transport metadata, never in messages.
- Fields are `snake_case` with explicit types and units. Keyed requests carry `string idempotency_key`. Instants use `google.protobuf.Timestamp`. Civil dates and schedules use explicit date types.
- Enum values are UPPER_SNAKE, prefixed with the enum name, and start with `<ENUM>_UNSPECIFIED = 0`.
- Each RPC has its own `<Rpc>Request` and `<Rpc>Response`. Shared shapes get their own messages.
- Before the first release you may renumber freely. After it, never reuse or renumber a field: mark removed fields `reserved`, and put breaking changes in `v2`.
- Document each RPC's permission, retry behavior and error reasons, and each field's units, bounds and presence, as above. `buf lint` with the `COMMENTS` category fails on any element without a comment. A short RPC guide in the service's docs adds what a proto comment cannot hold: the permission table, examples and recovery (`example/orders/docs/api.md`, checked by `grpcapi/rpcguide_test.go`).
- Regenerate in the same change and never edit `gen/`. `buf lint` and `buf breaking` run in CI ([shared-modules](shared-modules.md), [testing](testing.md)).
