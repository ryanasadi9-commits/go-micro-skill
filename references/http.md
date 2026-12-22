# HTTP

Read this when the service serves or calls HTTP. It covers the server, then outbound HTTP clients. Every HTTP service needs the same server, so it lives in the shared module (`example/common/httpserver`: routes, recovery, error responses, deadlines and draining). The service's `internal/adapter/inbound/httpapi` says which routes exist, under which access rule. `// ...` marks omitted lines.

## Server and routes

`example/orders/internal/adapter/inbound/httpapi/server.go`

```go
type Route struct {
	Pattern string // ServeMux pattern: "METHOD /path/{wildcard}"
	Policy  auth.Policy
	Handle  httpserver.HandlerFunc
}
// ...
// Routes is the only list of routes, so none can exist without a policy.
// api/openapi.yaml documents the same routes and access rules, and a test
// compares the two.
func Routes(health *httpserver.Health, orders commands.OrderCommands, maxBody int64) []Route {
	h := orderHandler{orders: orders, maxBody: maxBody}
	return []Route{
		{"POST /v1/orders", auth.Policy{Action: permission.PlaceOrder}, h.placeOrder},
		{"POST /v1/orders/{id}/cancel", auth.Policy{Action: permission.CancelOrder}, h.cancelOrder},
		{"GET /v1/orders/{id}", auth.Policy{Action: permission.ReadOrder}, h.getOrder},
		{"GET /livez", auth.Policy{Public: true}, health.Livez},
		{"GET /readyz", auth.Policy{Public: true}, health.Readyz},
	}
}
// ...
func NewServer(
	cfg configs.HTTP,
	shutdown config.Shutdown,
	verifier auth.Verifier,
	orders commands.OrderCommands,
) *httpserver.Server {
	health := &httpserver.Health{}
	var routes []httpserver.Route
	for _, r := range Routes(health, orders, cfg.MaxBodyBytes) {
		routes = append(routes, httpserver.Route{Pattern: r.Pattern, Handle: auth.Guard(verifier, r.Policy, r.Handle)})
	}
	return httpserver.New(httpserver.Options{
		Config:   cfg.Config,
		Shutdown: shutdown,
		Health:   health,
		Respond:  auth.Respond,
		Routes:   routes,
	})
}
```

`example/common/httpserver/server.go`

```go
func New(o Options) *Server {
	respond := o.Respond
	if respond == nil {
		respond = Respond
	}
	mux := http.NewServeMux()
	for _, rt := range o.Routes {
		mux.Handle(rt.Pattern, handler{handle: rt.Handle, respond: respond})
	}
	return &Server{
		shutdown: o.Shutdown,
		health:   o.Health,
		srv: &http.Server{
			Addr:              o.Config.Addr,
			Handler:           withDeadline(o.Config.RequestTimeout, mux),
			ReadHeaderTimeout: o.Config.ReadHeaderTimeout,
			ReadTimeout:       o.Config.ReadTimeout,
			WriteTimeout:      o.Config.WriteTimeout,
			IdleTimeout:       o.Config.IdleTimeout,
			MaxHeaderBytes:    o.Config.MaxHeaderBytes,
			ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
		},
	}
}
```

- Every route is registered from one table, and each entry carries its policy. The zero policy refuses everyone, so a route added without a rule fails closed. `api/openapi.yaml` describes the same table, and `httpapi/test/openapi_test.go` fails when a route, its method or its permission differs from it ([documentation](documentation.md#keep-the-docs-true)).
- Use `net/http` patterns with methods and wildcards (`"GET /v1/orders/{id}"`, read with `r.PathValue("id")`). ServeMux answers unknown paths with 404 and wrong methods with 405.
- Set every server timeout and `MaxHeaderBytes`. `withDeadline` gives each request a context deadline (`RequestTimeout`) shorter than `WriteTimeout`, so an error response can still be written. `WriteTimeout` is the backstop for handlers that ignore ctx.
- Route the server's own error log to slog.
- Streaming endpoints (server-sent events, long downloads) need deliberate per-route limits instead of the global write timeout. Use `http.NewResponseController` to set a deadline before each write. `Shutdown` waits for them without ending them: [streaming](streaming.md) shows the route table, the drain and resuming.

## Middleware

`example/common/httpserver/respond.go`

```go
// HandlerFunc returns its error instead of writing it. It must return an error
// only before it has written a response.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error
// ...
func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	defer func() {
		if v := recover(); v != nil {
			if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(v) // net/http's way to abort a response: let it through
			}
			panics.Log(r.Context(), "handler panic", v, "route", r.Pattern)
			h.fail(w, r, errPanic, time.Since(start))
		}
	}()
	if err := h.handle(w, r); err != nil {
		h.fail(w, r, err, time.Since(start))
	}
}
```

Access control is the service's: it wraps each handler with its rule.

`example/orders/pkg/auth/http.go`

```go
// Guard runs next only for a caller that p admits, with the verified identity
// in the request's context.
func Guard(v Verifier, p Policy, next httpserver.HandlerFunc) httpserver.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if p.Public {
			return next(w, r)
		}
		if p.Action == "" {
			return errNoPolicy
		}
		id, err := v.Verify(r.Context(), Bearer(r.Header.Values("Authorization")), p.Action)
		if err != nil {
			return err
		}
		return next(w, r.WithContext(WithIdentity(r.Context(), id)))
	}
}
```

A request body is read through one bounded decoder:

`example/orders/pkg/jsonbody/jsonbody.go`

```go
// Decode reads exactly one JSON object of at most limit bytes into dst and
// rejects unknown fields, which catches client typos. Ignore unknown fields
// instead if clients may send fields from a newer API version.
func Decode(w http.ResponseWriter, r *http.Request, limit int64, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return httpserver.ErrBodyTooLarge
		}
		return ErrBadJSON
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return ErrBadJSON
	}
	return nil
}
```

- Handlers return errors and never write them. One place maps, writes and logs, as in gRPC.
- A recovered panic becomes a 500 with the stack logged. `http.ErrAbortHandler` is re-raised, because net/http uses it to abort a response on purpose.
- Bound every body with `http.MaxBytesReader` and decode exactly one value. Choose an unknown-field policy per API and document it.

## Error responses

`example/common/httpserver/respond.go`

```go
// Respond follows the canonical google.rpc mapping, so these responses agree
// with gRPC-to-HTTP transcoders. Clients branch on the reason.
func Respond(err error) (int, ErrorBody) {
	switch {
	case errors.Is(err, context.Canceled):
		return Message(statusClientClosedRequest, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return Message(http.StatusGatewayTimeout, "deadline exceeded")
	case errors.Is(err, ErrBodyTooLarge):
		return http.StatusRequestEntityTooLarge, ErrorBody{Error: ErrorDetail{
			Reason: ErrBodyTooLarge.Reason(), Message: ErrBodyTooLarge.Error(),
		}}
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Kind() == errs.Internal {
		return Message(http.StatusInternalServerError, "internal error")
	}
	return status(e.Kind()), ErrorBody{Error: ErrorDetail{Reason: e.Reason(), Message: e.Error()}}
}
// ...
func status(k errs.Kind) int {
	switch k {
	case errs.Invalid, errs.FailedPrecondition:
		return http.StatusBadRequest
	case errs.NotFound:
		return http.StatusNotFound
	case errs.Conflict, errs.AlreadyExists:
		return http.StatusConflict
	case errs.Unavailable:
		return http.StatusServiceUnavailable
	case errs.ResourceExhausted:
		return http.StatusTooManyRequests
	default:
		return http.StatusInternalServerError
	}
}
// ...
// fail gives callers the safe message and reason, and operators the error text.
func (h handler) fail(w http.ResponseWriter, r *http.Request, err error, d time.Duration) {
	code, body := h.respond(err)
	logFailure(r, code, err, d)
	if code == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	WriteJSON(w, code, body)
}
```

A service adds the answers for errors of its own, such as failed authentication, and leaves the rest to `httpserver.Respond`:

`example/orders/pkg/auth/http.go`

```go
// Respond answers for the errors of this package and leaves the rest to
// httpserver.Respond.
func Respond(err error) (int, httpserver.ErrorBody) {
	switch {
	case errors.Is(err, ErrUnauthenticated):
		return httpserver.Message(http.StatusUnauthorized, "missing or invalid credentials")
	case errors.Is(err, ErrPermissionDenied):
		return httpserver.Message(http.StatusForbidden, "permission denied")
	case errors.Is(err, ErrUnavailable):
		return httpserver.Message(http.StatusServiceUnavailable, "authentication temporarily unavailable")
	}
	return httpserver.Respond(err)
}
```

- Every error response is JSON: `{"error": {"reason": "INVALID_SKU", "message": "sku must be ..."}}`. Internal errors carry only `{"error": {"message": "internal error"}}`.
- The service's `Respond` checks authentication errors, then `httpserver.Respond` context errors and business errors,, in the order SKILL.md §6 gives. A canceled request gets 499, although the client has usually gone already.
- Log the route pattern (`r.Pattern`), never the path: paths contain IDs, and patterns keep metric labels bounded.

## Handlers

`example/orders/internal/adapter/inbound/httpapi/order.go`

```go
func (h orderHandler) placeOrder(w http.ResponseWriter, r *http.Request) error {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		return errNoIdentity
	}
	var body PlaceOrderRequest
	if err := jsonbody.Decode(w, r, h.maxBody, &body); err != nil {
		return err
	}
	items := make([]commands.OrderItem, len(body.Items))
	for i, it := range body.Items {
		items[i] = commands.OrderItem{SKU: it.SKU, Quantity: it.Quantity}
	}
	res, err := h.orders.PlaceOrder(r.Context(), commands.PlaceOrderCommand{
		TenantID:       id.TenantID,
		CustomerID:     id.Subject,
		Items:          items,
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		return err
	}
	httpserver.WriteJSON(w, http.StatusCreated, Order{OrderID: res.OrderID, Status: res.Status})
	return nil
}
```

- Keyed operations take the `Idempotency-Key` header. A replay returns the same status and body as the original.
- Request and response shapes are structs with JSON tags, local to the adapter and exported only so that tests in `test/` and the OpenAPI check can read them. Domain types never get tags.

## Readiness and draining

`example/common/httpserver/server.go`

```go
	s.health.ready.Store(false)
	time.Sleep(s.shutdown.DrainDelay)

	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.shutdown.Timeout)
	defer cancel()
	if err := s.srv.Shutdown(stopCtx); err != nil {
		_ = s.srv.Close() // best effort: the error that matters is the timeout
		return fmt.Errorf("http: graceful shutdown timed out: %w", err)
	}
	return nil
}
```

- `/livez` answers 204 while the process runs. `/readyz` answers 204 while serving and 503 from the moment the drain starts.
- Readiness says whether this instance should get traffic. Don't fail it for an outage of a dependency that every instance shares: that removes every instance at once.
- `Shutdown` stops accepting connections and waits for active requests. When `Timeout` runs out, `Close` drops the rest and `Run` reports the timeout.

## Outbound HTTP clients

A client for another system's API is two things, kept apart:

- **The API itself** is in `pkg/<api>`: its paths, message shapes, authentication, status codes and timeouts. It knows nothing of this service, so it could move to another one unchanged.
- **The adapter** in `internal/adapter/outbound/<name>client` implements the service's port with it, and translates between the domain's words and the API's.

`example/notifications/internal/adapter/outbound/mailclient/client.go`

```go
func (c *Client) Send(ctx context.Context, n domain.Notification) (string, error) {
	id, err := c.api.Send(ctx, mailapi.Message{To: n.To, Template: n.Template, Params: n.Params}, n.Key())
	if errors.Is(err, mailapi.ErrRejected) {
		return "", fmt.Errorf("%w: %w", domain.ErrMessageRejected, err)
	}
	return id, err
}
```

`example/notifications/pkg/mailapi/client.go`

```go
// Send returns the provider's ID of the message. The same idempotencyKey
// returns the same ID instead of sending a second message.
func (c *Client) Send(ctx context.Context, m Message, idempotencyKey string) (string, error) {
	body, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("encode message: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build mail request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey.Reveal())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idempotencyKey)
	res, err := c.http.Do(req)
	if err != nil { // the outcome is unknown: the retry resends with the same key
		return "", fmt.Errorf("%w: mail request: %w", errs.ErrUnavailable, err)
	}
	defer func() { _ = res.Body.Close() }() // nothing to do if closing fails
	if err := statusError(res); err != nil {
		return "", err
	}
	return messageID(res.Body)
}
// ...
// statusError reads the status codes of an idempotent API, as the IETF
// Idempotency-Key draft defines them: 409 while the first request with the key
// runs, 422 when the key was used for a different message.
func statusError(res *http.Response) error {
	switch code := res.StatusCode; {
	case code == http.StatusTooManyRequests || code == http.StatusServiceUnavailable:
		return &busyError{status: code, after: retryAfter(res.Header.Get("Retry-After"))}
	case code == http.StatusConflict || code >= 500:
		return fmt.Errorf("%w: mail provider answered %d", errs.ErrUnavailable, code)
	case code == http.StatusBadRequest || code == http.StatusUnprocessableEntity ||
		code == http.StatusNotFound || code == http.StatusRequestEntityTooLarge:
		// The provider's explanation may quote the message, so it is not kept.
		return fmt.Errorf("%w: it answered %d", ErrRejected, code)
	case code < 200 || code > 299: // 401 and 403 too: the configuration is wrong
		return fmt.Errorf("mail provider answered %d", code)
	}
	return nil
}
```

- Never call remote services with `http.DefaultClient`, `http.Get` or any client without timeouts.
- Build one `*http.Client` per dependency and share it: clients are safe for concurrent use. Give every phase of the exchange a limit:

`example/notifications/pkg/mailapi/client.go`

```go
// NewHTTPClient bounds a request by timeout and each of its phases, keeps
// conns connections open and refuses redirects: the provider never redirects,
// and following one would drop the API key.
func NewHTTPClient(timeout time.Duration, conns int) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout: 3 * time.Second,
			IdleConnTimeout:     90 * time.Second,
			MaxIdleConnsPerHost: conns,
			ForceAttemptHTTP2:   true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
```

- Build every request with `http.NewRequestWithContext`. Escape path segments with `url.PathEscape` and build queries with `url.Values`.
- Check the status before decoding, bound the body with `io.LimitReader`, close it, and translate failures. Classification comes first, and the remote text never reaches your caller.
- Retry only requests that are idempotent under the remote API's contract, or that carry an idempotency key. Use a few attempts with jittered backoff inside the caller's deadline, and honor `Retry-After`. Retry at one layer only.
- Go drops `Authorization` on redirects to another host. For APIs that never redirect, SHOULD refuse redirects with `CheckRedirect`.

## Browser-facing APIs and gateways

- CORS allowlists origins. Never combine `Access-Control-Allow-Origin: *` with credentials.
- Set `Content-Type` on every response. SHOULD send `X-Content-Type-Options: nosniff`, and the other security headers your platform requires, from one middleware.
- Gateways apply rate limits (per tenant where applicable), strip identity headers they did not set, and pass the caller's remaining budget downstream ([service-types](service-types.md)).
