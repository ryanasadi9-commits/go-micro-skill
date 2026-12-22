# Guidance by service type

Combine these profiles as needed. Every profile keeps the layout and import rules of SKILL.md: the application wires the adapters, each inbound adapter calls a command port, and the service uses outbound ports only where it needs them.

| Example | Inbound adapter | Command in `port/inbound/commands/` | Outbound dependencies |
|---|---|---|---|
| Thumbnail generator (`example/thumbnails`) | `httpapi` | `MakeThumbnail` | None: it returns the bytes directly |
| Email delivery (`example/notifications`) | `consumer` | `DeliverNotification` | Delivery store, mail provider client |
| Catalog search | `grpcapi` | `SearchCatalog` | Read-only index repository |
| Billing | `grpcapi` and `consumer` | `PostPayment` | Ledger repository, outbox relay |
| Dashboard gateway | `httpapi` | `GetDashboard` | Downstream service clients |
| Nightly import | scheduled trigger in `consumer` | `ImportBatch` | Source client, checkpoint repository |

The rows pair a type of service with adapters that fit it, not the only ones that do: choose per task ([adapters](adapters.md)). For example, `example/thumbnails` puts its handler in `internal/adapter/inbound/httpapi/`, defines `MakeThumbnail` in `internal/port/inbound/commands/thumbnail.go`, implements it in `internal/service/thumbnail.go` and keeps its size limits in `internal/domain/`. Its `application` wires the handler to the service through the port. It needs no database, protobuf contract, broker or key table. `example/notifications` has a consumer instead of a server, and outbound ports for its delivery store and mail provider.

## CRUD and registries

- Use a unique natural key when two creations with the same key mean the same thing. Otherwise use an idempotency key, or report a duplicate as `AlreadyExists`.
- Guard updates with a version or another precondition, and never silently overwrite a newer change. A conflict tells the client to reload and reconsider.
- Define deletion, retention, restoration and what happens to references. Prefer explicit field masks for partial updates.
- Bound every list. Order it stably, with a unique tie-breaker. Bind page tokens to the caller and the filter. Use keyset pagination for large collections.

## Financial and ledger

- Use double entry: each business operation writes entries that sum to zero per currency. A write whose entries do not sum to zero is rejected as an internal error.
- Keep the business operation (type, status) apart from its accounting entries. Callers refer to the operation.
- Balances are a projection, updated in the same atomic unit as the entries, with relative updates under a lock or a conditional write. A reconciler can rebuild them from the entries. A rebuild never creates postings.
- Entries are append-only. A correction is a reversing operation linked to the original.
- Reservations reduce the available amount and expire.
- Long-running operations move from `PENDING` to a final status with a compare-and-set.
- Define currency precision, sign conventions, checked arithmetic and any explicit currency conversion. Every posting has a durable operation identity.

## Event-driven consumers and workers

What holds with any number of replicas and any backlog (bounded retries, poison messages, outbox relays, stale events, retention) is in [scaling](scaling.md).

- A consumer is an inbound adapter: it calls a command port and can run without a network server. It implements `Run(ctx)`: stop taking new messages when ctx ends, finish or release the ones in hand, then return.
- When publication must follow a committed change, write an outbox record in the same atomic unit as the change ([design-patterns](design-patterns.md#distributed-patterns)). The relay may publish more than once, so consumers deduplicate by stable event and consumer identities, committed with the effect.
- Acknowledge a message only after it has been durably accepted. Define ordering requirements, handling of missing events, bounded retries and a quarantine or dead-letter path. Keep the event's identity on redelivery.
- Bound concurrency with a fixed worker pool. A panic in a worker is recovered at the top of that worker, logged with its stack and reported. The message is not acknowledged.
- For replicated jobs, use a scheduler guarantee, an atomic claim or a lease with expiry, and a way to reject stale owners. In PostgreSQL, `FOR UPDATE SKIP LOCKED` selects and claims work in one step; row locks end with the transaction, so record ownership before long work. Other stores claim with a conditional write ([technology-selection](technology-selection.md#guarantees-and-their-mechanisms)). Every scheduled occurrence is safe to run twice. Claim the run in the scheduler, not in each job ([scaling](scaling.md#jobs-and-schedulers)).

`example/notifications` is a consumer: it reads notification events from NATS JetStream and sends email through a provider's API. It has no network server, database or protobuf contract.

`example/notifications/internal/service/notification.go`

```go
// DeliverNotification claims the delivery, sends, then records the send.
// Three mechanisms make a repeated event harmless:
//
//   - The claim stops two workers from sending at once, and the record stops
//     every later copy of the event.
//   - The provider's idempotency key covers what the record cannot: a send
//     whose outcome is unknown, or one that succeeded just before its record
//     failed. The retry sends with the same key, and the provider returns the
//     first result instead of sending again.
//   - The key covers a repeat only at the same provider and within its
//     window, so the store keeps the delivery's first send. Outside them the
//     service does not send: it fails with domain.ErrOutcomeUnknown, and an
//     operator, who can ask the provider, decides.
func (s *NotificationService) DeliverNotification(ctx context.Context, cmd commands.DeliverNotificationCommand) error {
	n := domain.Notification{
		TenantID: cmd.TenantID,
		EventID:  cmd.EventID,
		To:       cmd.To,
		Template: cmd.Template,
		Params:   cmd.Params,
	}
	if err := n.Check(); err != nil {
		return err
	}
	attempt := repository.Attempt{Provider: s.mail.Provider(n), Started: s.now()}
	claim, err := s.deliveries.Claim(ctx, n.Key(), s.limits.Lease, attempt)
	if errors.Is(err, domain.ErrAlreadyDelivered) {
		return nil // a redelivered or republished event
	}
	if err != nil {
		return err
	}
	if !s.providerWouldRecognize(claim.First, attempt) {
		return s.release(ctx, claim, domain.ErrOutcomeUnknown)
	}
	ref, err := s.mail.Send(ctx, n)
	if err != nil {
		return s.release(ctx, claim, err)
	}
	// If this fails, the retry claims again and sends with the same key.
	return s.deliveries.Complete(ctx, claim, ref)
}
```

- An effect outside your database cannot commit with the record of it, so two mechanisms share the work. A claim, which is a key created with a TTL, stops concurrent sends, and the record that replaces it stops later copies of the event. The provider's idempotency key, `n.Key()`, covers the rest: a send whose outcome is unknown, and a send whose record failed.
- The key covers a repeat only at the same provider and within its window, and a repeat can come late for reasons no retry budget bounds: downtime, a long outage, a late republish, a recovery. So the first claim records the first send, its time and provider, under a key without a lease, and the service checks both before every send. Outside them it sends nothing and fails with `OUTCOME_UNKNOWN`, which dead-letters the event for an operator who can ask the provider. `configs` also rejects a `CONSUMER_MAX_ATTEMPTS × (CONSUMER_ACK_WAIT + CONSUMER_RETRY_MAX)` that does not end before that limit, so that ordinary retries never reach it. The records are kept longer (`DELIVERY_RETAIN`, 7 days by default), for producers that republish late.
- Each worker pulls one message when it is free, so no message waits in a prefetch buffer while its `AckWait` runs, and `AckWait` only has to outlast `CONSUMER_HANDLE_TIMEOUT`. A message is finished under that deadline, detached from shutdown, because a send cut short has an unknown outcome. The platform's termination grace period must exceed it.
- The adapter settles each message one way: acknowledge it, retry it with jittered exponential backoff, or dead-letter it. Unavailable, Conflict, ResourceExhausted, Internal and unclassified errors are retried; the rest are dead-lettered at once, and retried ones after `CONSUMER_MAX_ATTEMPTS`. A provider's `Retry-After` raises the backoff up to `CONSUMER_RETRY_MAX`.
- Count attempts in the adapter and switch off the broker's redelivery limit (`MaxDeliver: -1`), so that a message whose dead-letter copy failed is redelivered, not dropped. A redelivery past the last attempt is only copied again, after a backoff, as `ATTEMPTS_EXHAUSTED`: sending it would exceed the attempts, however long the dead-letter stream is down. Copy first, then end the message (`TermWithReason`): ending it removes it from a work-queue stream. The copy carries the reason and attempt count in headers, and its `Nats-Msg-Id` lets the stream drop a second copy made within its duplicate window.
- A panic is recovered for each message, logged with its type and stack, and the value only for a `runtime.Error`, then retried like any failure, so a message that always panics ends as a dead letter instead of stopping the worker.
- Without a network server, the process reports trouble by exiting: once the client stops reconnecting, `Run` fails and the platform restarts the process. Log one line per failed attempt, at Warn for transient errors and at Error for unclassified ones and dead letters, never with the recipient or parameters. Alert on the dead-letter stream's depth.
- The event names the tenant and the recipient, and the consumer cannot verify either. The adapter's package doc says who may publish, and the broker's permissions enforce it.
- On Kafka the same shape holds. Commit an offset only after its message is settled, dead-letter by producing to a dead-letter topic before committing, and keep the claim and the record. Partitions bound ordering, so concurrency comes from partitions, or from per-key workers that commit in order.
- Document a consumer for its producers and its operators: an AsyncAPI document of the channels it receives from and sends to, an events page with the fields, limits, guarantees, retries and the dead-letter reasons with what to do about each, and an operations page that says how to tell it is healthy without an HTTP endpoint. It has no OpenAPI document and no health routes it does not serve (`example/notifications/docs/events.md`, [documentation](documentation.md#the-pages)).

## Gateways and backends for frontends

- Authenticate at ingress, discard identity assertions you did not create, and pass on only verifiable identity. The owning service still makes the final authorization decision.
- Bound fan-out, concurrency and payload sizes. Pass the caller's remaining budget downstream, and define whether partial results are acceptable.
- Apply rate limits, security headers and the error mapping of SKILL.md §6. Leave business decisions to the owning service.

## Integrations: third-party APIs and webhooks

- Vendor clients sit behind outbound ports. Domain types never carry vendor types.
- Classify every answer the provider can give. `example/notifications/internal/adapter/outbound/mailclient` follows the IETF Idempotency-Key draft: 409 means the first request with the key is still running and is retried, like 429, 503 and other 5xx; 400, 404, 413 and 422 reject the message for good; 401, 403 and redirects are configuration errors, retried and logged at Error. It keeps no part of the provider's error body, which may quote the recipient.
- Before an irreversible call, record the durable intent and a provider reference. Use the provider's idempotency support, and reconcile an uncertain outcome before retrying.
- Verify a webhook's signature over the original bytes, before decoding. Enforce the replay window where the provider supports one, deduplicate by provider and event ID, and acknowledge only after durable acceptance.
- Give each operation an explicit deadline and suitable transport timeouts ([http](http.md)). Don't put a short global timeout on long-lived streams. Add circuit breakers where the dependency's failure behavior justifies them.

## Read and reporting services

- Prefer read-only credentials. Define the maximum acceptable replica lag, and how read-after-write consistency is provided where it is required.
- Bound expensive queries with filters, resource budgets or pagination. Stream large exports with cancellation and backpressure. Keep projections rebuildable from their source of truth.
- Include the authorization scope in every cache key. State freshness, invalidation and consistency expectations.

## Multi-service workflows

- Give each long-running operation one owner. Persist each step's identity, its status and the next action. Hand off with durable events or commands: a local transaction cannot guarantee a remote effect.
- Define retry, reconciliation and compensation for every step. A compensation is a separate business action with its own idempotency and failure policy. Provide an observable final state and a recovery path for unresolved outcomes.
- Set one end-to-end attempt budget instead of independent retry loops at every layer. Use deadlines, jittered backoff and bounded concurrency, and retry only operations that are safe to repeat.

## Stateless compute and streaming

- A pure transformation uses the inbound adapter, command port, service and domain, and no repository. Bound CPU time, memory, payload size and concurrent work, and check cancellation between chunks.

`example/thumbnails` is one: an HTTP service with no storage, credentials or outbound ports. Its documentation is one README beside its OpenAPI contract.

`example/thumbnails/internal/service/thumbnail.go`

```go
// MakeThumbnail checks the requested size, takes a slot before it reads the
// image, and checks the image's dimensions before it decodes the pixels:
// each step bounds the cost of the next. Decoding cannot be interrupted, so
// ctx is checked before it and between the bands of the shrink.
func (s *ThumbnailService) MakeThumbnail(
	ctx context.Context,
	cmd commands.MakeThumbnailCommand,
) (commands.MakeThumbnailResult, error) {
	box, err := domain.NewBox(cmd.Width, cmd.Height)
	if err != nil {
		return commands.MakeThumbnailResult{}, err
	}
	release, err := s.acquire(ctx)
	if err != nil {
		return commands.MakeThumbnailResult{}, err
	}
	defer release()

	data, err := io.ReadAll(cmd.Image)
	if err != nil {
		return commands.MakeThumbnailResult{}, fmt.Errorf("read image: %w", err)
	}
	cfg, name, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return commands.MakeThumbnailResult{}, decodeError(err)
	}
	format, err := domain.ParseFormat(name)
	if err != nil {
		return commands.MakeThumbnailResult{}, err
	}
	if err := domain.CheckImageSize(cfg.Width, cfg.Height); err != nil {
		return commands.MakeThumbnailResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return commands.MakeThumbnailResult{}, err
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return commands.MakeThumbnailResult{}, decodeError(err)
	}
	w, h := box.Fit(src.Bounds().Dx(), src.Bounds().Dy())
	thumb, err := imaging.Shrink(ctx, src, w, h)
	if err != nil {
		return commands.MakeThumbnailResult{}, err
	}
	out, err := encode(thumb, format)
	if err != nil {
		return commands.MakeThumbnailResult{}, err
	}
	return commands.MakeThumbnailResult{Image: out, ContentType: format.ContentType()}, nil
}
```

- Let each check bound the next step: the requested size before a slot, a slot before reading the upload, the header's dimensions before decoding. A small file can declare a huge image.
- The command carries the upload as an `io.Reader`, so a request that waits for a slot holds no image in memory. The adapter bounds it with `http.MaxBytesReader` and translates its errors, because the service knows no HTTP: a body over the limit is 413, one cut short is 400 and logged at Info.
- A full service waits at most `WORK_MAX_WAIT`, then fails with `Unavailable`, reason `BUSY`: shedding load beats queueing until every caller's deadline passes. Size `WORK_MAX_JOBS` by memory as well as CPUs: a 16-megapixel 16-bit PNG took 146 MB and 0.5 s.
- The standard decoders cannot be interrupted, so the limits bound them. Importing a decoder registers its format, so import only those you accept, and allowlist the format the decoder reports (`domain.ParseFormat`), in case a dependency registers another.
- Re-encode every output, even one that needs no scaling: a fresh encoding carries none of the upload's metadata, such as an EXIF location.
- With no data and no caller identity, the service verifies no credentials, and its package doc says why: the network admits only the gateway, which authenticates callers and limits their rate.
- For streams, specify the order, delivery, limits, slow-consumer policy and every way a stream ends, with what the client does next, then follow [streaming](streaming.md). Deduplicate effects independently of the connection's lifetime.

## Batch and scheduled jobs

Every replica starts every job, so the scheduler claims each run for one of them ([scaling](scaling.md#jobs-and-schedulers)).

- A job is a binary in `cmd/<job>/main.go` with the same shape as a server: `application.New`, then a `Run` that returns when the work is done or ctx ends. Its exit status reports the outcome.
- Give each run a stable identity and process bounded batches. Advance the checkpoint only after the batch's effects are durable, so repeating the last batch after a crash is safe. Report partial failures, and document how to resume.
