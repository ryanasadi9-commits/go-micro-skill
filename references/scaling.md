# Scale with replicas and data

Read this when a service runs as more than one replica, has a job, a relay or a consumer, has a list, a search or an export, or keeps a table that grows. A service that passes its tests with one replica and a few rows can still fail on all of these. `// ...` marks omitted lines.

Contents: [jobs and schedulers](#jobs-and-schedulers) · [retention](#retention) · [queries that stay fast](#queries-that-stay-fast) · [retries that never block](#retries-that-never-block) · [outbox relay](#outbox-relay) · [consumers](#consumers) · [the cost of one request](#the-cost-of-one-request) · [hot rows and shared limits](#hot-rows-and-shared-limits) · [questions to answer](#questions-to-answer)

## Jobs and schedulers

Every replica starts every job, and a deploy starts them all again. A job that is correct alone runs twice with two replicas: a duplicate charge, two events, two emails. Claim each run **in the scheduler**, so that no job can forget to:

`example/orders/pkg/jobs/jobs.go`

```go
// Claimer decides which replica runs a job. Claim reports whether this caller
// may run name now: true at most once per every, whoever asks, restarts
// included.
type Claimer interface {
	Claim(ctx context.Context, name string, every time.Duration) (bool, error)
}
// ...
// try bounds a run by the period, so a slow run cannot overlap the next one.
func (s *Scheduler) try(ctx context.Context, j Job) {
	if ctx.Err() != nil {
		return
	}
	claimed, err := s.claimer.Claim(ctx, j.Name, j.Every)
	if err != nil {
		slog.ErrorContext(ctx, "job claim failed", "job", j.Name, "error", err)
		return
	}
	if !claimed {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, j.Every)
	defer cancel()
	if err := j.Run(ctx); err != nil {
		slog.ErrorContext(ctx, "job failed", "job", j.Name, "error", err)
	}
}
```

The claim is one conditional write on the state the replicas share, with the store's clock, so replicas with skewed clocks still agree:

`example/orders/pkg/jobs/postgres.go`

```go
// Claim relies on the row lock of ON CONFLICT DO UPDATE: of two replicas
// asking at once, the second sees the first's start time and claims nothing.
func (c *PostgresClaimer) Claim(ctx context.Context, name string, every time.Duration) (bool, error) {
	tag, err := c.pool.Exec(ctx, `
		INSERT INTO job_runs (name, started_at) VALUES ($1, now())
		ON CONFLICT (name) DO UPDATE SET started_at = now()
		 WHERE job_runs.started_at <= now() - make_interval(secs => $2)`,
		name, every.Seconds())
	if err != nil {
		return false, fmt.Errorf("claim job %s: %w", name, err)
	}
	return tag.RowsAffected() == 1, nil
}
```

- A claim means "at most one start per period", not exactly once. The job is still safe to repeat: it may be cut short, and then it waits for the next period.
- A run is bounded by its period, so a slow run cannot overlap the next. Work that does not fit a period is split into batches that each commit and resume.
- Another store offers the same claim: a conditional create with a TTL, or a lease with a fencing token. `time.Ticker` alone, a lock in memory and "we only run one replica" are not claims.
- Test it with two schedulers on one claimer (`example/orders/pkg/jobs/test`), and say in the operations page which jobs exist and how often they run.

## Retention

Every table, bucket and topic has a retention rule, or a stated reason to grow for ever, as business records do. The ones that are forgotten are the ones the plumbing writes: idempotency keys, processed event IDs, sent outbox rows, job history, sessions and audit trails.

- Keep a row for longer than the longest time it is needed: a client's retry window, the broker's redelivery and republish window. Say what happens to a request that arrives later.
- Delete in bounded batches that the table has an index for, from a claimed job ([idempotency](idempotency.md#4-replays-retention-and-long-running-work) shows one). One unbounded `DELETE` holds locks and leaves a table full of dead rows.
- For very large append-only tables, partition by time and drop partitions.
- The retention is a setting with a default, listed in the operations page.

## Queries that stay fast

A query is bounded by the page or batch it asks for, never by the size of a table or of a tenant.

- **Lists** page by key: `WHERE (created_at, id) < ($1, $2) ORDER BY created_at DESC, id DESC LIMIT $3`, with a maximum page size and an index that matches. `OFFSET` reads every row it skips. Fetch one row more than the page to know whether there is a next one, instead of `count(*)` on every page. A total that the product needs comes from a maintained counter or is labeled approximate.
- **Search** has an index that serves it (a trigram index for substrings, full text for words), or is not offered.
- **Exports** stream in keyset batches. Never collect the IDs or the rows in memory first.
- **One request or event touches the rows it changes.** To change one member's site, select it by the keys in the message; never load or lock every site of the company. Lock several rows in one stable order.
- **Plans** are read, with `EXPLAIN (ANALYZE, BUFFERS)`, on data of production size. A plan on ten rows says nothing.

## Retries that never block

One item that cannot succeed must not slow down or stop the others.

- Back off **the item**: count its attempts and set when it is next due. A loop whose interval grows with every failure makes one bad item delay all the others.
- **Bound the attempts.** Past the limit, set the item aside (dead-letter, parked row), alert, and give operators a way to replay it.
- **Tell the two failures apart.** An item the destination refuses is the item's problem. A destination that is down is everyone's: back off the loop, and do not spend the items' attempts on it, or an outage parks everything.
- Retry at one layer, with jitter, inside a budget.

## Outbox relay

When a state change must be published, insert the event in the same transaction, and let a relay publish it. The examples have no outbox; this is the shape, run against PostgreSQL:

```sql
CREATE TABLE outbox (
    id              bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    key             text        NOT NULL,
    payload         jsonb       NOT NULL,
    attempts        integer     NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    parked_at       timestamptz,
    sent_at         timestamptz
);
CREATE INDEX outbox_due_idx ON outbox (id) WHERE sent_at IS NULL AND parked_at IS NULL;
CREATE INDEX outbox_unsent_key_idx ON outbox (key, id) WHERE sent_at IS NULL;
CREATE INDEX outbox_sent_idx ON outbox (sent_at) WHERE sent_at IS NOT NULL;
```

Each relay leases a batch in one statement, publishes with no transaction open, then records each result:

```sql
UPDATE outbox SET next_attempt_at = now() + make_interval(secs => $2)
 WHERE id IN (
       SELECT o.id FROM outbox o
        WHERE o.sent_at IS NULL AND o.parked_at IS NULL AND o.next_attempt_at <= now()
          AND NOT EXISTS (SELECT 1 FROM outbox earlier
                           WHERE earlier.key = o.key AND earlier.id < o.id AND earlier.sent_at IS NULL)
        ORDER BY o.id
        LIMIT $1
          FOR UPDATE SKIP LOCKED)
RETURNING id, key, payload, attempts;
```

```sql
UPDATE outbox SET sent_at = now() WHERE id = $1;
```

```sql
UPDATE outbox
   SET attempts = attempts + 1,
       next_attempt_at = now() + make_interval(secs => $2),
       parked_at = CASE WHEN attempts + 1 >= $3 THEN now() END
 WHERE id = $1;
```

- `SKIP LOCKED` and the lease let every replica relay, without a leader. The lease outlasts publishing the whole batch.
- `NOT EXISTS` keeps one key's events in order, and a parked row then holds back its own key and no other. Drop the clause if order does not matter.
- IDs follow commit order within a key only if the transactions that write one key's events are serialized, for example by the row lock on the aggregate they change.
- A relay that dies after publishing publishes again: consumers deduplicate by event ID.
- Delete sent rows after the retention, in batches. Alert on parked rows and on the age of the oldest unsent one.

## Consumers

The loop in `example/notifications/pkg/jetconsumer` counts attempts per message and dead-letters past the limit, so one message never holds a worker for ever:

`example/notifications/pkg/jetconsumer/consumer.go`

```go
// Backoff uses full jitter so that retries after an outage spread out. An
// error with a RetryAfter method raises the delay, never past RetryMax, which
// keeps retries inside a provider's idempotency window.
func (cfg Config) Backoff(attempt uint64, err error) time.Duration {
	ceiling := cfg.RetryBase
	for i := uint64(1); i < attempt && ceiling < cfg.RetryMax; i++ {
		ceiling *= 2
	}
	delay := rand.N(min(ceiling, cfg.RetryMax)) //nolint:gosec // jitter needs no cryptographic randomness
	var hint interface{ RetryAfter() time.Duration }
	if errors.As(err, &hint) {
		delay = max(delay, min(hint.RetryAfter(), cfg.RetryMax))
	}
	return delay
}
```

- **Never retry one message in place without a limit.** With ordered partitions, an endless retry stops the partition.
- **A dependency every message needs is down:** pause fetching and probe, rather than spend each message's attempts. Where attempts are spent anyway, make `attempts × delay` outlast the outages you expect, and document how to replay dead letters.
- **Setting a message aside breaks order.** Later messages of its key overtake it. If the effects depend on order, hold that key's later messages too, or make the handler order-independent: a version on each event, and effects that merge instead of overwrite.
- **Dropping a stale event is a decision about its whole content.** An older revision may be dropped only if the newer one replaces everything it carried. If it asks for effects (items requested, a location added, money moved), apply them, or publish events that carry the full state.
- **Deduplication records expire** after the broker can no longer redeliver, not before.

## The cost of one request

List the calls each hot request makes before it reaches its use case: authentication, permission lookup, rate limit, idempotency claim. Each is multiplied by the request rate and holds a connection.

- Cache what every request needs and rarely changes, such as permissions or tenant settings, for a short TTL, and state how stale it can be. Where revocation must be immediate, say so and pay for the lookup.
- Size the pool for the calls a request holds it for, and keep `replicas × pool` below the store's connection limit.
- **Readiness** fails only for what every request needs. A cache or rate limiter that is down degrades the routes that use it, failing open or closed as each route states, instead of removing every replica at once.
- **Guards are scoped like the thing they protect.** A freshness or quota check that looks at one tenant or partition must not reject the others: a global flag turns one tenant's lag into everyone's outage.

## Hot rows and shared limits

A row that every write of a tenant updates, such as a counter, a quota or a sequence, serializes those writes: its ceiling is about one write per transaction time, so a 5 ms transaction allows about 200 per second for that tenant, however many replicas run. That is often enough. State the number, and beyond it shard the counter or reserve in blocks. Measure it ([testing](testing.md#load-and-latency-targets)).

## Questions to answer

Before a service is called scalable, each answer is in its design or operations page:

- What happens when two replicas run this job, relay or consumer at once, and when all of them restart together?
- Which tables grow, and what deletes from each?
- What is the largest result, lock set or memory a single request or event can cause?
- What does one item that always fails do to the items behind it?
- What fails when each dependency is down, and for which tenants?
- What is the first thing that stops the service scaling out, and at what rate?
