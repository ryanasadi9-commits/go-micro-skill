# Streaming

Rules for gRPC streams, server-sent events and WebSockets: calls that outlive a single request and response. They add to SKILL.md, and everything there still applies. The snippets extend the orders example with a stream of order events. They are not part of `example/`: they were built in a copy of it and tested there with `-race` and the example's lint configuration, depguard included, on grpc-go 1.86 and Go 1.27. `// ...` marks omitted lines.

Contents: [the contract](#1-write-the-contract-first) · [the port](#2-the-port-send-is-the-backpressure) · [resume positions](#3-resume-positions) · [catching up](#4-catch-up-then-go-live) · [limits](#5-limits) · [lifetime](#6-lifetime-drain-expiry-and-cancellation) · [clients](#7-clients-resume-with-backoff) · [server-sent events and WebSockets](#8-server-sent-events-and-websockets) · [tests](#9-tests)

## 1. Write the contract first

A stream promises more than a unary call does. Document, on the RPC or the route:

- **Messages**: what one means, and their order: per key, per tenant or none.
- **Delivery**: at most once, or at least once with a resume position. A client that resumes skips what it has already seen.
- **Limits**: message size, open streams per caller, lifetime and idle time.
- **Endings**: every way the stream ends has a status and a reason, and the client knows what to do with each.

```proto
service OrderEventService {
  // WatchOrders sends the caller's order events: first the retained ones
  // after `after`, then new ones as they commit.
  //
  // Order: by `seq`, which increases in commit order within the tenant.
  // Delivery: at least once. Resume after the last `seq` you handled, and
  // skip events you have already seen.
  // Limits: 20 open streams per tenant; more fail with RESOURCE_EXHAUSTED,
  // reason TOO_MANY_STREAMS. A stream ends when the token expires.
  // Ends: UNAVAILABLE, reason SERVER_DRAINING, when the server restarts:
  // resume with backoff and jitter. RESOURCE_EXHAUSTED, reason
  // STREAM_LAGGED, when the client fell behind: resume the same way.
  // UNAUTHENTICATED when the token expires: resume with a fresh token.
  // FAILED_PRECONDITION, reason RESUME_POINT_EXPIRED, when `after` is older
  // than the retained history: reload the orders, then resume after the
  // `seq` that the reload returns.
  rpc WatchOrders(WatchOrdersRequest) returns (stream WatchOrdersResponse);
}
```

## 2. The port: send is the backpressure

```go
// OrderEvents is the inbound port of a stream.
type OrderEvents interface {
	// WatchOrders calls send for each event after cmd.After, in order, until
	// ctx ends or send fails. send blocks while the client is slow, so the
	// backpressure reaches the service.
	WatchOrders(ctx context.Context, cmd WatchOrdersCommand, send func(OrderEvent) error) error
}
```

- The transport's `send` blocks while the client reads slowly, so the service slows down with it and no layer buffers without bound. In grpc-go, `Send` blocks once the flow-control windows and write buffers are full. In the test, a client that stopped reading blocked it after 12 events of 16 KiB.
- Never hold a transaction, a row lock or a pooled connection while calling `send`. Read a page, release it, then send.
- grpc-go allows one goroutine to `Send` while another calls `Recv`, but never two senders on one stream. Send from the handler's goroutine.
- A client that stops reading but keeps its connection blocks `Send` until the connection closes. Keepalive does not notice, because the client's transport still answers pings. `MaxConnectionAge` and its grace bound how long ([limits](#5-limits)).

## 3. Resume positions

- A resume position must grow in commit order. A PostgreSQL sequence or identity column does not: numbers are taken at insert and commit in any order. A reader that saw 2 and resumes after it never sees the 1 that commits later.
- In PostgreSQL, take the position from a counter row per scope, in the transaction that writes the event. The row lock makes the next writer wait for the commit, so positions commit in order:

```sql
UPDATE event_counters SET seq = seq + 1 WHERE tenant_id = $1 RETURNING seq
```

- Take the counter as late in the transaction as you can, so the lock is held briefly. A busy tenant still writes its events one at a time. If that is too slow, or the store is not relational, take positions from a log that assigns them at append, such as a Kafka partition offset or a JetStream sequence.
- Publish to the live feed only after the commit, from an outbox relay ([service-types](service-types.md#event-driven-consumers-and-workers)), in position order per scope.
- Keep events long enough for clients to resume. An older position fails with `FAILED_PRECONDITION`, reason `RESUME_POINT_EXPIRED`: the client reloads the current state and resumes from the position that the reload returns.
- Validate a position sent by a client like any other input: a decimal number in range.

## 4. Catch up, then go live

```go
// WatchOrders subscribes before it catches up from storage, so no event can
// fall between the stored and the live ones, and it skips live events it
// has already sent.
func (s *EventService) WatchOrders(ctx context.Context, cmd commands.WatchOrdersCommand, send func(commands.OrderEvent) error) error {
	if cmd.TenantID == "" || cmd.CustomerID == "" {
		return domain.ErrIdentityRequired
	}
	release, err := s.limits.acquire(cmd.TenantID)
	if err != nil {
		return err
	}
	defer release()
	sub := s.feed.Subscribe(cmd.TenantID, cmd.CustomerID)
	defer sub.Close()

	last := cmd.After
	for { // a page at a time, with no transaction open while sending
		page, err := s.store.EventsAfter(ctx, cmd.TenantID, cmd.CustomerID, last, s.pageSize)
		if err != nil {
			return err
		}
		for _, e := range page {
			if err := send(toCommandEvent(e)); err != nil {
				return err
			}
			last = e.Seq
		}
		if len(page) < s.pageSize {
			break
		}
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-sub.Lagged():
			return domain.ErrStreamLagged
		case e := <-sub.Events():
			if e.Seq <= last {
				continue // already sent while catching up
			}
			if err := send(toCommandEvent(e)); err != nil {
				return err
			}
			last = e.Seq
		}
	}
}
```

- Subscribe before catching up. An event that commits during the catch-up reaches the subscription, and the `Seq <= last` check skips any that the catch-up already sent.
- `EventStore` and `EventFeed` are outbound ports in `repository`, so the service never sees the broker or the database.
- The feed's adapter fans one replica's broker subscription out to that replica's streams. Each subscriber gets a bounded buffer, and when one is full the adapter drops the subscriber, not the event:

```go
// Publish hands e to the customer's subscribers without blocking. The
// broker consumer calls it in Seq order, for committed events only.
func (h *Hub) Publish(tenantID, customerID string, e domain.OrderEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs[scope{tenantID, customerID}] {
		select {
		case s.events <- e:
		default: // the buffer is full: drop the subscriber
			h.removeLocked(s)
			close(s.lagged)
		}
	}
}
```

- A dropped stream ends with `RESOURCE_EXHAUSTED`, reason `STREAM_LAGGED`. The client resumes and catches up from storage, where nothing is lost, and one slow client never blocks the feed or the others.
- Choose the slow-consumer policy per stream. Dropping the subscriber suits resumable streams. A stream without resume either blocks its producer, which suits a single consumer, or coalesces, for example by sending only the latest state of each key.

## 5. Limits

```go
		grpc.MaxConcurrentStreams(cfg.MaxStreamsPerConn), // the default is unlimited
		grpc.KeepaliveParams(keepalive.ServerParameters{
			MaxConnectionAge:      cfg.MaxConnectionAge,      // moves long-lived clients onto new replicas
			MaxConnectionAgeGrace: cfg.MaxConnectionAgeGrace, // then closes the connection, streams and all
			Time:                  time.Minute,               // pings a quiet connection
			Timeout:               20 * time.Second,          // and closes it if the ping goes unanswered
		}),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             30 * time.Second, // disconnects clients that ping more often
			PermitWithoutStream: true,
		}),
```

- By default grpc-go allows unlimited streams per connection, and connections never age or idle out. Set all three options.
- `MaxConnectionAge` spreads long-lived clients over new replicas, and grpc-go adds ±10% jitter to it. After `MaxConnectionAgeGrace`, whatever is still open, streams included, ends with `UNAVAILABLE`. A stream therefore lives at most the age plus the grace, so every client must be able to resume.
- Clients must ping less often than `MinTime`, or the server disconnects them (`too_many_pings`).
- Cap open streams per tenant in the service, so that every transport obeys one limit:

```go
// acquire reserves a stream for tenantID, or fails with
// domain.ErrTooManyStreams. Call release when the stream ends.
func (l *streamLimits) acquire(tenantID string) (release func(), err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open[tenantID] >= l.limit {
		return nil, domain.ErrTooManyStreams
	}
	l.open[tenantID]++
	return sync.OnceFunc(func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.open[tenantID]--; l.open[tenantID] == 0 {
			delete(l.open, tenantID)
		}
	}), nil
}
```

- The cap holds per replica. A quota across replicas needs a shared counter.
- `ErrTooManyStreams` has the kind `errs.ResourceExhausted`, which maps to `RESOURCE_EXHAUSTED` and HTTP 429.
- `MaxRecvMsgSize` bounds each message, not the stream. Client and bidirectional streams also need a cap on the number or rate of messages.

## 6. Lifetime: drain, expiry and cancellation

`GracefulStop` waits for every open call, streams included. One stream that runs for hours holds the drain until `Timeout` and is then cut off. End the streams yourself, once the load balancers have stopped sending new calls:

```go
	s.health.Shutdown() // every service reports NOT_SERVING from now on
	time.Sleep(s.shutdown.DrainDelay)
	s.endStreams() // open streams end with Unavailable, and their clients resume elsewhere
```

`endStreams` cancels the server's `draining` context. The example's `streamDrain` interceptor already ends every stream then, health `Watch` included ([grpc](grpc.md#server)). A service with its own streams extends it to end a stream when the credential expires too:

```go
// streamLifetime ends a stream when the server starts draining or the
// caller's credential expires, and reports which: Unavailable tells the
// client to resume on another replica, Unauthenticated to resume with a
// fresh token. It runs after authentication, which put the identity in ctx.
func (s *Server) streamLifetime(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	ctx, cancel := context.WithCancelCause(ss.Context())
	defer cancel(nil)
	stop := context.AfterFunc(s.draining, func() { cancel(errDraining) })
	defer stop()
	if id, ok := auth.FromContext(ctx); ok && !id.ExpiresAt.IsZero() {
		expiry := time.AfterFunc(time.Until(id.ExpiresAt), func() { cancel(auth.ErrUnauthenticated) })
		defer expiry.Stop()
	}
	err := handler(srv, &contextStream{ServerStream: ss, ctx: ctx})
	if cause := context.Cause(ctx); err != nil && cause != nil && ss.Context().Err() == nil {
		return cause // this server ended the stream, not the client
	}
	return err
}
```

- Canceling the context ends a stream the next time the handler looks at it. A `Send` that is already blocked on a client that stopped reading returns only when the connection closes. In the test, a drain waited until `Timeout` ran out and `Stop` closed the connection. Such a client therefore holds a drain for the whole `Timeout`, which is one more reason for `DrainDelay` plus `Timeout` to fit inside the platform's grace period (SKILL.md §7).
- Add the credential's expiry to `auth.Identity`. The example's JWT verifier checks `exp` but does not return it, because the example has no authenticated streams. Authorization ran when the stream opened, so ending the stream at expiry bounds how long a revoked caller keeps receiving.
- A drained stream carries the reason `SERVER_DRAINING`. `logFailure` logs Unavailable at Error but exempts this reason, or every deploy would log one error per open stream.
- When the client leaves, the stream's context ends, a blocked `Send` returns a transport status, and the service returns. The example's `streamErrors` reports such a call as Canceled, at Info. Reporting the transport status as an internal error would log every disconnect at Error.

## 7. Clients: resume with backoff

```go
// Watch follows the caller's order events after `after`. When a stream ends
// with a status worth retrying, it reconnects with backoff and resumes after
// the last event that handle accepted. An event can arrive twice across a
// reconnect, so handle must skip a Seq it has already seen.
func (c *Client) Watch(ctx context.Context, after uint64, handle func(domain.OrderEvent) error) error {
	for failures := 0; ; failures++ {
		err := c.follow(ctx, &after, &failures, handle)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !retryable(err) {
			return fmt.Errorf("order events: %w", err)
		}
		if err := sleep(ctx, backoff(failures)); err != nil {
			return err
		}
	}
}

// follow runs one stream until it ends. Each event that handle accepts moves
// after forward and resets failures, so a stream that made progress is
// retried at once.
func (c *Client) follow(ctx context.Context, after *uint64, failures *int, handle func(domain.OrderEvent) error) error {
	stream, err := c.events.WatchOrders(ctx, &ordersv1.WatchOrdersRequest{After: *after})
	if err != nil {
		return err
	}
	for {
		resp, err := stream.Recv()
		if err != nil {
			return err
		}
		e := resp.GetEvent()
		if err := handle(domain.OrderEvent{Seq: e.GetSeq(), OrderID: e.GetOrderId(), Status: e.GetStatus()}); err != nil {
			return err
		}
		*after, *failures = max(*after, e.GetSeq()), 0 // a resent event never moves it back
	}
}

// retryable reports whether a stream that ended with err is worth opening
// again: the server drained, the client fell behind or hit a limit, or the
// stream ended cleanly.
func retryable(err error) bool {
	switch status.Code(err) {
	case codes.Unavailable, codes.ResourceExhausted:
		return true
	default:
		return errors.Is(err, io.EOF)
	}
}

// backoff returns a delay with full jitter: random, up to base*2^n capped at
// maxBackoff, so clients that lost the same replica do not return in step.
func backoff(n int) time.Duration {
	return rand.N(min(maxBackoff, baseBackoff<<min(n, 16)) + 1) //nolint:gosec // jitter, not a secret
}
```

- The client is an outbound adapter, so it hands `handle` domain types, never generated ones.
- Resume after the last event handled, and never move the position back: a server may resend an older event.
- A stream that ends with `UNAUTHENTICATED` after it worked had its token expire. Credentials that fetch a token per call get a fresh one on the next attempt. Retry once, and stop if the fresh token is refused too.
- Stop on any other status, and translate it like the error of any failed call ([grpc](grpc.md)).

## 8. Server-sent events and WebSockets

```go
// watchOrders handles GET /v1/orders/events as server-sent events. Each
// event's id is its sequence number, so a reconnecting EventSource resumes
// by sending it back in Last-Event-ID.
func (h eventHandler) watchOrders(w http.ResponseWriter, r *http.Request) error {
	start := time.Now()
	id, ok := auth.FromContext(r.Context())
	if !ok {
		return errNoIdentity
	}
	after, err := resumePoint(r)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(r.Context())
	defer cancel(nil)
	stop := context.AfterFunc(h.draining, func() { cancel(errDraining) })
	defer stop()

	rc := http.NewResponseController(w)
	started := false // only the writer goroutine touches it until Wait returns
	write := func(format string, args ...any) error {
		// Each write gets its own deadline, in place of the server's WriteTimeout.
		if err := rc.SetWriteDeadline(time.Now().Add(h.writeTimeout)); err != nil {
			return err
		}
		if !started { // the status goes out with the first event or heartbeat
			started = true
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-store")
			// A random reconnection delay spreads the clients of a draining replica.
			if _, err := fmt.Fprintf(w, "retry: %d\n\n", 1000+rand.IntN(4000)); err != nil { //nolint:gosec // jitter, not a secret
				return err
			}
		}
		if _, err := fmt.Fprintf(w, format, args...); err != nil {
			return err
		}
		return rc.Flush()
	}

	events := make(chan commands.OrderEvent) // unbuffered, so a slow client still blocks send
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		cmd := commands.WatchOrdersCommand{TenantID: id.TenantID, CustomerID: id.Subject, After: after}
		return h.events.WatchOrders(gctx, cmd, func(e commands.OrderEvent) error {
			select {
			case events <- e:
				return nil
			case <-gctx.Done():
				return gctx.Err()
			}
		})
	})
	g.Go(func() error {
		heartbeat := time.NewTicker(h.heartbeat)
		defer heartbeat.Stop()
		for {
			select {
			case e := <-events:
				data, err := json.Marshal(orderEventJSON{OrderID: e.OrderID, Status: e.Status})
				if err != nil {
					return err
				}
				if err := write("id: %d\nevent: order\ndata: %s\n\n", e.Seq, data); err != nil {
					return err
				}
			case <-heartbeat.C:
				if err := write(": ping\n\n"); err != nil { // keeps proxies from closing a quiet stream
					return err
				}
			case <-gctx.Done():
				return gctx.Err()
			}
		}
	})
	err = g.Wait()
	if cause := context.Cause(ctx); cause != nil && r.Context().Err() == nil {
		err = cause // the server ended the stream: say why
	}
	if !started {
		return err // nothing is written yet, so the error still gets its status
	}
	// The response has started, so an error can only end it. Log the ones
	// that the client or a drain did not cause.
	if err != nil && r.Context().Err() == nil && !errors.Is(err, errDraining) {
		code, _ := toResponse(err)
		logFailure(r, code, err, time.Since(start))
	}
	return nil
}
```

- Keep stream routes out of the request deadline. The example wraps the whole mux in `withDeadline`. Wrap each route instead, and skip the streams, so the route table still holds every route:

```go
	for _, rt := range routes {
		var h http.Handler = guard(verifier, rt.policy, rt.handle)
		if !rt.stream { // a stream has its own lifetime, not the request deadline
			h = withDeadline(cfg.RequestTimeout, h)
		}
		mux.Handle(rt.pattern, h)
	}
```

- `WriteTimeout` cuts a stream that outlives it: in the test, a stream with writes every 50 ms stopped after four. Set a deadline before each write with `http.NewResponseController`, and flush after it.
- Write nothing until the first event or heartbeat, so an error that the service returns at once, such as `TOO_MANY_STREAMS`, still gets its status. A browser `EventSource` reconnects only after a stream that began with 200 ends. After any other status it stops for good, so document which statuses a client must retry itself.
- `Shutdown` waits for active handlers and does not end them. Register `endStreams` with `RegisterOnShutdown`.
- Send a heartbeat comment (`: ping`) more often than the shortest idle timeout of the proxies on the path.
- A reconnecting `EventSource` sends the last `id` in `Last-Event-ID`. Take the first connection's position from the query (`?after=`), and let `Last-Event-ID` win, because a reconnect keeps the original URL and its stale `after`. Validate both: `resumePoint` accepts only a decimal `uint64`.
- WebSockets: `Shutdown` neither tracks nor closes hijacked connections, so close them from `RegisterOnShutdown` with status 1001 (going away). Set a read limit, ping to find dead peers, and write from one goroutine per connection unless the library documents concurrent writes as safe.

## 9. Tests

The snippets above were tested against the real server, over `bufconn` or a loopback listener, and each control test showed the failure that its safeguard prevents:

- A client that stops reading blocks `Send`, and `Send` returns once the client leaves. The call is logged as Canceled at Info. Before the `streamErrors` fix, it was logged at Error as Internal.
- A drain ends open streams with `UNAVAILABLE`, reason `SERVER_DRAINING`, logs no error, and the server stops well within its timeout. Without `endStreams`, `GracefulStop` keeps waiting.
- An expiring token ends its stream with `UNAUTHENTICATED`, and `MaxConnectionAge` with its grace ends a stream with `UNAVAILABLE`. A drain does not unblock a `Send` stuck on a client that stopped reading: the `Send` returns when `Stop` closes the connection after `Timeout`.
- Catching up and going live send every event once and in order, even when events commit during the catch-up. A slow subscriber is dropped alone, and the per-tenant cap refuses one stream too many and frees the slot when a stream ends.
- A client resumes after the last event handled, survives a resent older event, stops on a status it must not retry, and returns when canceled during backoff.
- Server-sent events resume from `Last-Event-ID` or the query, with the header winning, refuse a malformed position, keep the status of an early refusal, send heartbeats, outlive `WriteTimeout` and end on a drain. Without `RegisterOnShutdown`, `Shutdown` waits for the stream.
- Against PostgreSQL 16: with an identity column, a reader that resumed after 2 never saw 1. With a counter row, the second writer waited for the first commit, and positions committed in order.
