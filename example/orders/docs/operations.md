# Orders: data and operations

How the service stores its data and how to configure, run, observe, recover, deploy and roll it back. The process is stateless: everything durable is in PostgreSQL.

## Data

```mermaid
erDiagram
    orders ||--|{ order_items : has
    orders {
        text tenant_id PK
        text id PK
        text customer_id
        text status
        timestamptz created_at
        timestamptz updated_at
    }
    order_items {
        text tenant_id PK, FK
        text order_id PK, FK
        integer position PK
        text sku
        integer quantity
    }
    idempotency_keys {
        text tenant_id PK
        text scoped_key PK
        text fingerprint
        jsonb result
        timestamptz created_at
    }
    job_runs {
        text name PK
        timestamptz started_at
    }
```

- **orders** holds one row per order. `tenant_id` leads the primary key, as it leads every key, so one tenant's rows can never point at another's. `orders_status_check` allows only PLACED, PAID and CANCELLED.
- **order_items** holds the items, numbered by `position` in the order they were placed. Its foreign key on `(tenant_id, order_id)` keeps items with their order, and `order_items_quantity_check` keeps quantities positive. The other item rules live in the domain, because they may change.
- **idempotency_keys** holds one row per claimed key: the fingerprint of the request and, once the transaction commits, the outcome as JSON. The index on `created_at` serves batched deletion.
- **job_runs** holds one row per periodic job: when its last run started. A replica runs a job only if it can move that time forward by the job's period.
- The tables have no other indexes: every request reads by primary key.

A PostgreSQL test compares this diagram with the schema that the migrations create.

### Migrations

- `migrations/postgres/` holds the schema as numbered golang-migrate files, such as `000001_create_orders.up.sql` and `000002_create_job_runs.up.sql`. A migration that has run anywhere never changes: fix forward with a new file.
- The service does not migrate at startup. Apply migrations before deploying the code that needs them, for example with `migrate -path migrations/postgres -database "$DB_URL" up`.
- Each migration must keep the running release working: expand first, deploy, and contract in a later release.
- The `.down.sql` files are for development and tests. `000001` drops every table: never run it in production.

### Retention

| Table | What bounds it |
|---|---|
| `idempotency_keys` | Every `CLEANUP_INTERVAL`, one replica deletes the keys older than `IDEMPOTENCY_RETENTION`, 1000 rows at a time, so no delete holds locks for long. |
| `job_runs` | One row per job. |
| `orders`, `order_items` | **Limitation:** kept forever. There is no archive or deletion. |

### Idempotency key retention

A retry that arrives after its key is deleted runs as a new request: it places a second order. Keep the window longer than any client's longest retry, and treat shortening it as a contract change. `TestPruneDeletesOnlyOldKeysInBatches` covers the deletion.

The schedule of the job lives in `job_runs`, so adding replicas or restarting them does not run it more often: `TestPostgresClaimerAdmitsOneReplicaPerPeriod` and `TestAJobRunsOncePerPeriodAcrossReplicas`.

## Configuration

The service reads environment variables once, at startup. An empty value counts as unset. Invalid settings stop the start with a message that names every problem, never a value.

| Variable | Default | Meaning |
|---|---|---|
| `AUTH_ISSUER` | required | The `iss` that tokens must carry. |
| `AUTH_AUDIENCE` | required | The audience that tokens must name in `aud`. |
| `AUTH_JWKS_URL` | required | Where the issuer publishes its signing keys. Fetched at startup, refreshed every hour and, at most every 5 minutes, when a token names an unknown key. |
| `DB_URL` | required, secret | The PostgreSQL connection URL, password included. |
| `DB_MAX_CONNS` | `0` | Size of the connection pool. 0 keeps the pgx default: the number of CPUs, at least 4. |
| `DB_CONNECT_TIMEOUT` | `5s` | How long to wait for a new connection. |
| `DB_STATEMENT_TIMEOUT` | `5s` | The longest a statement may run. Must be shorter than `GRPC_CALL_TIMEOUT` and `HTTP_REQUEST_TIMEOUT`. |
| `DB_LOCK_TIMEOUT` | `2s` | The longest a statement waits for a lock, such as a concurrent request's key. Must be shorter than `DB_STATEMENT_TIMEOUT`. |
| `DB_IDLE_IN_TX_TIMEOUT` | `30s` | PostgreSQL ends a session that idles this long inside a transaction. |
| `GRPC_ADDR` | `:50051` | Listen address of the gRPC server. |
| `GRPC_CALL_TIMEOUT` | `10s` | The longest a unary call may run. |
| `GRPC_MAX_RECV_BYTES` | `4194304` | Largest gRPC message accepted, 4 MiB. |
| `GRPC_MAX_STREAMS_PER_CONN` | `100` | Concurrent calls per client connection. |
| `GRPC_MAX_CONNECTION_AGE` | `30m` | Connections are closed after about this long, so clients spread over new replicas. |
| `GRPC_MAX_CONNECTION_AGE_GRACE` | `15s` | Time for calls in flight on an aged connection. At least `GRPC_CALL_TIMEOUT`. |
| `HTTP_ADDR` | `:8080` | Listen address of the HTTP server. |
| `HTTP_REQUEST_TIMEOUT` | `10s` | The longest a request may run. Shorter than `HTTP_WRITE_TIMEOUT`, so the error can still be written. |
| `HTTP_READ_HEADER_TIMEOUT` | `5s` | Time to read the request headers. |
| `HTTP_READ_TIMEOUT` | `10s` | Time to read the whole request. |
| `HTTP_WRITE_TIMEOUT` | `15s` | Time to write the response. |
| `HTTP_IDLE_TIMEOUT` | `60s` | How long an idle keep-alive connection stays open. |
| `HTTP_MAX_HEADER_BYTES` | `65536` | Largest request header, 64 KiB. |
| `HTTP_MAX_BODY_BYTES` | `1048576` | Largest request body, 1 MiB. |
| `SHUTDOWN_DRAIN_DELAY` | `5s` | How long the servers keep serving after reporting not ready. |
| `SHUTDOWN_TIMEOUT` | `20s` | How long the drain may take before the remaining calls are cut off. |
| `IDEMPOTENCY_RETENTION` | `168h` | How long an idempotency key is kept, 7 days. Longer than any client retries. |
| `CLEANUP_INTERVAL` | `1h` | How often old keys are deleted, by one replica. |

`configs/test/config_test.go` checks this table against the code: every variable, every default, and which variables are required or secret.

### Secrets

`DB_URL` is the only secret. Inject it from the platform's secret store. The service keeps it in a `config.Secret`, which prints as `[REDACTED]` in logs, errors and formatted values. The auth variables are public settings.

## Startup, readiness and shutdown

**Startup** stops at the first step that fails, and the process exits with status 1 and an `orders stopped` log line that names the step:

1. Load and validate the configuration.
2. Open the database pool and check, with one query, that the session limits are in force.
3. Fetch the issuer's signing keys.
4. Start the job scheduler and the gRPC and HTTP servers. Each server reports ready once it serves: `/readyz` answers 204, and the gRPC health service reports `SERVING`.

Readiness does not watch the database afterwards: during a database outage the service stays ready and answers `UNAVAILABLE`. `/livez` answers 204 while the process runs.

**Shutdown** starts on SIGTERM or SIGINT. Both servers drain at the same time:

1. `/readyz` answers 503 and gRPC health reports `NOT_SERVING`.
2. The servers keep serving for `SHUTDOWN_DRAIN_DELAY`, so load balancers stop sending traffic.
3. Open gRPC streams end with `SERVER_DRAINING`. The servers stop accepting work and wait up to `SHUTDOWN_TIMEOUT` for the requests in flight.
4. Requests still running then are cut off, a job in hand is canceled, to run again in its next period, the pool closes and the process exits.

`SHUTDOWN_DRAIN_DELAY` plus `SHUTDOWN_TIMEOUT` (25 s by default) must fit in the platform's termination grace period, such as Kubernetes' `terminationGracePeriodSeconds` (30 s by default). A second signal stops the process at once.

## Observability

Logs are JSON lines on standard output. Successful requests are not logged.

| Message | When | Fields |
|---|---|---|
| `request failed` | an HTTP request failed | `route` (the pattern, never the path with IDs), `status`, `duration`, `reason`; `error` for 5xx other than 504 |
| `rpc failed` | a gRPC call failed | `rpc`, `code`, `duration`, `request_id` when the caller sent a valid one, `reason`; `error` for server-side failures |
| `handler panic` | a handler panicked; the caller got a 500 or `INTERNAL` | `route` or the method, `panic_type`, `stack`, and the value for runtime errors only |
| `rollback failed` | a rollback failed on a connection that was still open | `error` |
| `deleted old idempotency keys` | a cleanup run deleted keys | `count` |
| `job claim failed`, `job failed` | a periodic job could not read its schedule, or its run failed; it is tried again | `job`, `error` |
| `orders stopped` | the process is exiting because startup or a server failed | `error` |

Client errors log at Info, timeouts at Warn and server errors at Error. A failed `SERVER_DRAINING` stream logs at Info.

**Limitation:** there are no metrics or traces. Until there are, count `request failed` and `rpc failed` lines by `status` or `code`. **Proposed:** OpenTelemetry metrics for request rate, errors and duration per route, and the pool's acquire wait time.

## Troubleshooting

| Symptom | Likely cause | What to do |
|---|---|---|
| Startup fails with `load config:` or `invalid config:` | A value does not parse, a required variable is missing, or two settings contradict each other. | The message names each problem. Fix the variables. |
| Startup fails with `reach database:` | PostgreSQL is unreachable, or `DB_URL` is wrong. | Check the address, the network path and the credentials. The message never contains the password. |
| Startup fails with `database session limits are not in force` | A connection pooler, such as PgBouncer, dropped the startup parameters. | Set `statement_timeout`, `lock_timeout` and `idle_in_transaction_session_timeout` on the database role. |
| Startup fails with `load token signing keys:` | The JWKS cannot be fetched. | Check `AUTH_JWKS_URL` and the egress path to the issuer. |
| Many 401s after the issuer rotated its keys | Tokens name a key the cache does not hold yet. | It refreshes within 5 minutes if the JWKS is reachable. Check the egress path to the issuer. |
| 503s with reason `UNAVAILABLE` | Statements pass `DB_STATEMENT_TIMEOUT`, or the database refuses connections. | The `error` field says which. Check the database's load and slow queries. |
| 409s with reason `CONCURRENT_UPDATE` | Requests wait more than `DB_LOCK_TIMEOUT` for a lock: clients retry with the same key while the first attempt still runs, or long transactions hold rows. | Check the client's backoff, then look for long transactions in `pg_stat_activity`. |
| 500s with an internal reason in the log | See [Internal reasons](#internal-reasons). | |
| `http: graceful shutdown timed out` or `grpc: graceful stop timed out` at exit | Requests outlived `SHUTDOWN_TIMEOUT`. | Their clients get errors and retry. Find the slow route in the logs. |

### Internal reasons

These reasons appear in logs, never in responses:

| Reason | Meaning | What to do |
|---|---|---|
| `CORRUPT_ORDER` | A stored order breaks a structural rule: no items, an empty field, an unknown status or a quantity below 1. The service refuses to serve it. | Find the row with the queries below and repair it within the rules, or restore it. |
| `IDENTITY_REQUIRED` | A use case ran without a verified tenant and customer: a wiring bug in an inbound adapter. | Report it as a bug. The request did nothing. |
| `INVALID_ORDER` | A new order got a malformed ID or no owner: a bug in ID generation or wiring. | Report it as a bug. The request did nothing. |

The log line does not include the order ID, so find corrupt rows directly:

```sql
SELECT o.tenant_id, o.id FROM orders o
 WHERE o.id = '' OR o.tenant_id = '' OR o.customer_id = ''
    OR NOT EXISTS (SELECT 1 FROM order_items i WHERE i.tenant_id = o.tenant_id AND i.order_id = o.id);
SELECT tenant_id, order_id, position FROM order_items WHERE sku = '';
```

## Recovery

- **Restart freely.** The process holds no state, and PostgreSQL rolls back every transaction that did not commit.
- **Keep the keys.** Deleting an idempotency key that a client may still retry turns the retry into a new order.
- **Repair data within the rules.** A hand-made change must keep the invariants of [domain.md](domain.md#invariants): a known status, reachable from the previous one, and 1 to 100 valid items.
- **After a database restore,** orders and keys are consistent with each other because they live in one database. Requests acknowledged after the restore point are lost, and a client retry of one of them runs it again.

## Deployment and rollback

The repository has no deployment pipeline, so these are the steps any pipeline must keep:

1. Apply new migrations. They only expand the schema, so the running release keeps working.
2. Roll out the new release gradually. Old and new replicas serve side by side against the same schema.
3. Watch `request failed` and `rpc failed` rates by status, and the readiness of new replicas.

**Rollback:** deploy the previous release. Its schema is still there, because migrations expand in one release and contract only in a later one. Never roll back by running a down migration. A release that needs a schema change to roll back must not ship.
