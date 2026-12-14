# HTTP

Read this when the service serves or calls HTTP. It covers the server from `example/orders/internal/adapter/inbound/httpapi`, then rules for outbound HTTP clients. `// ...` marks omitted lines.

## Server and routes

`example/orders/internal/adapter/inbound/httpapi/server.go`

```go
// Routes are registered only from this table, so none can exist without a
// policy.
type route struct {
	pattern string // ServeMux pattern: "METHOD /path/{wildcard}"
	policy  policy
	handle  handlerFunc
}

func NewServer(cfg configs.HTTP, shutdown configs.Shutdown, verifier auth.Verifier, orders commands.OrderCommands) *Server {
	s := &Server{shutdown: shutdown}
	mux := http.NewServeMux()
	for _, rt := range s.routes(orderHandler{orders: orders, maxBody: cfg.MaxBodyBytes}) {
		mux.Handle(rt.pattern, guard(verifier, rt.policy, rt.handle))
	}
	s.srv = &http.Server{
		Addr:              cfg.Addr,
		Handler:           withDeadline(cfg.RequestTimeout, mux),
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    cfg.MaxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
	}
	return s
}

// api/openapi.yaml documents the same routes and access rules, and a test
// compares the two.
func (s *Server) routes(h orderHandler) []route {
	return []route{
		{"POST /v1/orders", policy{action: "orders.place"}, h.placeOrder},
		{"POST /v1/orders/{id}/cancel", policy{action: "orders.cancel"}, h.cancelOrder},
		{"GET /v1/orders/{id}", policy{action: "orders.read"}, h.getOrder},
		{"GET /livez", policy{public: true}, s.livez},
		{"GET /readyz", policy{public: true}, s.readyz},
	}
}
```

- Every route is registered from one table, and each entry carries its policy. The zero policy refuses everyone, so a route added without a rule fails closed. `api/openapi.yaml` describes the same table, and `httpapi/openapi_test.go` fails when a route, its method or its permission differs from it ([documentation](documentation.md#keep-the-docs-true)).
- Use `net/http` patterns with methods and wildcards (`"GET /v1/orders/{id}"`, read with `r.PathValue("id")`). ServeMux answers unknown paths with 404 and wrong methods with 405.
- Set every server timeout and `MaxHeaderBytes`. `withDeadline` gives each request a context deadline (`RequestTimeout`) shorter than `WriteTimeout`, so an error response can still be written. `WriteTimeout` is the backstop for handlers that ignore ctx.
- Route the server's own error log to slog.
- Streaming endpoints (server-sent events, long downloads) need deliberate per-route limits instead of the global write timeout. Use `http.NewResponseController` to set a deadline before each write. `Shutdown` waits for them without ending them: [streaming](streaming.md) shows the route table, the drain and resuming.

## Middleware

`example/orders/internal/adapter/inbound/httpapi/middleware.go`

```go
// The zero policy admits nobody.
type policy struct {
	public bool   // no credential needed: health endpoints only
	action string // permission the verified caller must hold
}

// handlerFunc is a handler that returns its error instead of writing it.
// It must return an error only before it has written a response.
type handlerFunc func(w http.ResponseWriter, r *http.Request) error
// ...
func (f handlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	defer func() {
		if v := recover(); v != nil {
			if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(v) // net/http's way to abort a response: let it through
			}
			logPanic(r, v)
			writeError(w, r, errPanic, time.Since(start))
		}
	}()
	if err := f(w, r); err != nil {
		writeError(w, r, err, time.Since(start))
	}
}

func guard(v auth.Verifier, p policy, h handlerFunc) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if p.public {
			return h(w, r)
		}
		if p.action == "" {
			return errNoPolicy
		}
		id, err := v.Verify(r.Context(), bearerToken(r), p.action)
		if err != nil {
			return err
		}
		return h(w, r.WithContext(auth.WithIdentity(r.Context(), id)))
	}
}
// ...
// decodeJSON reads exactly one JSON object of at most limit bytes into dst
// and rejects unknown fields, which catches client typos. Ignore unknown
// fields instead if clients may send fields from a newer API version.
func decodeJSON(w http.ResponseWriter, r *http.Request, limit int64, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return errBodyTooLarge
		}
		return errBadJSON
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errBadJSON
	}
	return nil
}
```

- Handlers return errors and never write them. One place maps, writes and logs, as in gRPC.
- A recovered panic becomes a 500 with the stack logged. `http.ErrAbortHandler` is re-raised, because net/http uses it to abort a response on purpose.
- Bound every body with `http.MaxBytesReader` and decode exactly one value. Choose an unknown-field policy per API and document it.

## Error responses

`example/orders/internal/adapter/inbound/httpapi/middleware.go`

```go
// writeError gives callers the safe message and reason, and operators the error
// text.
func writeError(w http.ResponseWriter, r *http.Request, err error, d time.Duration) {
	code, body := toResponse(err)
	logFailure(r, code, err, d)
	if code == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	writeJSON(w, code, body)
}
// ...
// httpStatus follows the canonical google.rpc mapping, so these responses
// agree with gRPC-to-HTTP transcoders. Clients branch on the reason.
func httpStatus(k errs.Kind) int {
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
```

- Every error response is JSON: `{"error": {"reason": "INVALID_SKU", "message": "sku must be ..."}}`. Internal errors carry only `{"error": {"message": "internal error"}}`.
- `toResponse` checks context and authentication errors before business errors, in the order SKILL.md §6 gives. A canceled request gets 499, although the client has usually gone already.
- Log the route pattern (`r.Pattern`), never the path: paths contain IDs, and patterns keep metric labels bounded.

## Handlers

`example/orders/internal/adapter/inbound/httpapi/order.go`

```go
func (h orderHandler) placeOrder(w http.ResponseWriter, r *http.Request) error {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		return errNoIdentity
	}
	var body placeOrderRequest
	if err := decodeJSON(w, r, h.maxBody, &body); err != nil {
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
	writeJSON(w, http.StatusCreated, orderJSON{OrderID: res.OrderID, Status: res.Status})
	return nil
}
```

- Keyed operations take the `Idempotency-Key` header. A replay returns the same status and body as the original.
- Request and response shapes are unexported structs with JSON tags, local to the adapter. Domain types never get tags.

## Readiness and draining

`example/orders/internal/adapter/inbound/httpapi/server.go`

```go
	s.ready.Store(false)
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

- Never call remote services with `http.DefaultClient`, `http.Get` or any client without timeouts.
- Build one `*http.Client` per dependency in `application`, and share it: clients are safe for concurrent use. Give every phase of the exchange a limit:

```go
// newRatesClient returns the client for one dependency. The caller's ctx
// bounds each request; the timeouts bound each phase of it.
func newRatesClient() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second, // backstop for callers without a deadline
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   3 * time.Second,
			ResponseHeaderTimeout: 5 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConnsPerHost:   16,
			ForceAttemptHTTP2:     true,
		},
	}
}
```

- Build every request with `http.NewRequestWithContext`. Escape path segments with `url.PathEscape` and build queries with `url.Values`.
- Check the status before decoding, bound the body with `io.LimitReader`, close it, and translate failures. Classification comes first, and the remote text never reaches your caller:

```go
func (c *RatesClient) Rate(ctx context.Context, currency string) (domain.Rate, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/rates/"+url.PathEscape(currency), nil)
	if err != nil {
		return domain.Rate{}, fmt.Errorf("build rates request: %w", err)
	}
	res, err := c.http.Do(req)
	if err != nil { // also wraps context errors, which the edge maps first
		return domain.Rate{}, fmt.Errorf("%w: rates request: %w", errs.ErrUnavailable, err)
	}
	defer func() { _ = res.Body.Close() }() // nothing to do if closing fails
	switch {
	case res.StatusCode == http.StatusNotFound:
		return domain.Rate{}, domain.ErrUnknownCurrency
	case res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500:
		return domain.Rate{}, fmt.Errorf("%w: rates service answered %d", errs.ErrUnavailable, res.StatusCode)
	case res.StatusCode != http.StatusOK:
		return domain.Rate{}, fmt.Errorf("rates service answered %d", res.StatusCode)
	}
	var body rateJSON
	if err := json.NewDecoder(io.LimitReader(res.Body, maxRateBytes)).Decode(&body); err != nil {
		return domain.Rate{}, fmt.Errorf("decode rates response: %w", err)
	}
	return body.toDomain()
}
```

- Retry only requests that are idempotent under the remote API's contract, or that carry an idempotency key. Use a few attempts with jittered backoff inside the caller's deadline, and honor `Retry-After`. Retry at one layer only.
- Go drops `Authorization` on redirects to another host. For APIs that never redirect, SHOULD refuse redirects with `CheckRedirect`.

## Browser-facing APIs and gateways

- CORS allowlists origins. Never combine `Access-Control-Allow-Origin: *` with credentials.
- Set `Content-Type` on every response. SHOULD send `X-Content-Type-Options: nosniff`, and the other security headers your platform requires, from one middleware.
- Gateways apply rate limits (per tenant where applicable), strip identity headers they did not set, and pass the caller's remaining budget downstream ([service-types](service-types.md)).
