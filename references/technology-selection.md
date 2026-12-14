# Choosing technology

Read this when a task adds a store, broker, protocol, cache, authentication mechanism, format, library or runtime, or when the user asks which to use. It says how to decide, not what exists: check every specific against the technology's documentation and the client version you pin. [adapters](adapters.md) covers building the adapter once the choice is made.

Contents: [precedence](#precedence) · [how to decide](#how-to-decide) · [guarantees and their mechanisms](#guarantees-and-their-mechanisms) · [criteria by category](#criteria-by-category) · [a technology new to the codebase](#a-technology-new-to-the-codebase) · [recording the decision](#recording-the-decision)

## Precedence

1. **What the user asked for.** An explicit requirement wins. If it conflicts with the project, such as a second database next to the one the team runs, follow it and name the cost. If it cannot meet a requirement, such as an eventually consistent store guarding a uniqueness rule, say so before building and propose the smallest change that can.
2. **What the project and platform run.** Read `go.mod`, `deployments/`, the CI files, the infrastructure code and the docs. A technology already in use that can meet the requirement is the default, because the team already runs, monitors, backs up and upgrades it.
3. **What the requirements select.** Turn them into guarantees ([below](#guarantees-and-their-mechanisms)) and pick the simplest technology that provides each with margin.
4. **Operating cost and simplicity.** Among the options that meet every guarantee, take the one that is cheapest to run and to reverse, with the fewest new moving parts: often the standard library, a store the service already has, or no infrastructure at all ([how to decide](#how-to-decide)). If two options are still equal, state the one you assume, and ask when the choice would be costly to reverse.

The examples' technologies are not on this list. Their tests show how an adapter keeps the rules, not which technology a task needs: choose first, then follow an example whose technology you chose ([adapters](adapters.md#what-the-examples-show)), or the adapter contract for one without an example.

"We might need it later" selects nothing. The port already makes a later switch cheap.

## How to decide

1. **Write each requirement as a guarantee**, with a number where there is one: "a reservation is applied once", "p99 under 50 ms at 2,000 requests/s", "an accepted event survives the loss of one node", "results may be 5 s stale".
2. **List the mechanisms that provide each guarantee**, and drop every technology that has none.
3. **Weigh what remains by operating cost**: who runs it, how it is backed up, restored and upgraded, what it costs at the expected load, and what the team already knows. A managed service usually costs more money and less attention.
4. **Prefer fewer moving parts and easier reversal.** One store that meets every guarantee beats two that each meet some. No store beats one, when the state can be recomputed or belongs to someone else.
5. **Record the decision** in a line ([below](#recording-the-decision)).

## Guarantees and their mechanisms

The rules in SKILL.md protect guarantees, not technologies. Each guarantee needs a mechanism the chosen technology really provides. When it has none, change the design or the technology, never the guarantee. The entries below are starting points to verify, not a complete list.

**One effect per intent** (uniqueness, deduplication; [idempotency](idempotency.md)):

- Relational: a primary key or unique constraint, written in the transaction that makes the effect.
- MongoDB: a unique index, or the key as `_id`. A write across documents needs a transaction, which needs a replica set or a sharded cluster.
- DynamoDB: a conditional put (`attribute_not_exists`), or `TransactWriteItems` with a condition on the key item and the effect in the same call.
- NATS KV and etcd: create-if-absent, checked by revision (`natskv` in `example/notifications`).
- Cassandra: a lightweight transaction (`INSERT ... IF NOT EXISTS`). Each one is a consensus round, so keep it to the claim.
- Redis: `SET key value NX PX <ms>` claims a key, but replication is asynchronous and a failover can lose an acknowledged write. It never guards money on its own.
- Search engines: never. A search is near-real-time, so it cannot see a write that has just happened.
- Brokers: deduplicate in the consumer by the event's ID. Broker-side windows, such as JetStream's `Nats-Msg-Id` or the SQS FIFO deduplication ID, only narrow the duplicates.

**Several records change together:**

- Relational: one transaction, owned by one repository method.
- Document stores: model the aggregate as one document, whose write is atomic, or use a multi-document transaction where the store has one.
- DynamoDB: `TransactWriteItems`, within its item and size limits, or one item per aggregate.
- Cassandra: a batch within one partition is atomic and isolated. Across partitions, a logged batch only ensures that every write eventually applies, so model the aggregate as one partition.
- Redis: `MULTI`/`EXEC` or a script, with every key in one hash slot.
- Object storage: no multi-object atomicity. Write new objects, then switch one pointer with a conditional write.
- Across stores or services: there is no atomic unit. Use an outbox, or a saga with compensations ([design-patterns](design-patterns.md)).

**A stale update is refused** (optimistic concurrency):

- Relational: `UPDATE ... WHERE version = $n`, then check the rows affected.
- MongoDB: the version in the update's filter, then check the matched count.
- DynamoDB: a condition expression on the version attribute.
- NATS KV and etcd: update with the last revision you read.
- Cassandra: `UPDATE ... IF version = ?`.
- Elasticsearch: `if_seq_no` and `if_primary_term` on the write.
- HTTP APIs and object stores that support it: `If-Match` with the ETag.

**Order:**

- Kafka keeps order within a partition: key by the entity whose order matters. With retries, keep the producer idempotent.
- NATS JetStream keeps a stream's order, but parallel workers and redeliveries do not. For per-key order, partition the subjects or run one worker per key.
- RabbitMQ keeps a queue's order for one consumer; competing consumers, prefetch and requeues reorder. Use a single active consumer, or route by key to several queues.
- SQS: standard queues do not order. FIFO queues order within a message group.
- With any broker, a redelivery can arrive after a later message. Carry a version or a timestamp, and when only the latest state matters, ignore what is older than what you hold.

**Delivery and durability:**

- Brokers deliver at least once, so consumers deduplicate. Exactly-once holds only within a broker's own boundary, such as Kafka transactions from topic to topic. An effect in your store or at a vendor still needs deduplication.
- An accepted message survives a node loss with Kafka `acks=all` and `min.insync.replicas` of 2 or more, a replicated JetStream stream (three replicas), RabbitMQ quorum queues with publisher confirms, or once SQS's `SendMessage` returns.
- Redis is a cache unless persistence and replicas are configured, and even then a failover can lose acknowledged writes.

**Expiry and leases:**

- Expiry precise enough for a lease: Redis `PX`, NATS KV per-key TTL, etcd leases. Expiry that deletes lazily: DynamoDB TTL, which can take days, and MongoDB TTL indexes, which a background task applies. Check the expiry on read when it matters.
- A lease that guards exclusive work carries a fencing token, such as a revision or an increasing number, which the protected store checks. Then a holder that stalled past its lease cannot write.

**Freshness of derived reads:**

- Search indexes, caches, read replicas and projections lag behind their source. State the bound, and never check an invariant against them. Elasticsearch makes a document searchable after a refresh (1 s by default), while a get by ID sees it at once.
- Where a client must read its own writes, read from the primary or return the written state in the response.

## Criteria by category

**Storage.** Start from the access pattern and the guarantees, then the volume, the retention, and who else reads the data.

| Shape of the data and its use | Fits | Watch for |
|---|---|---|
| Business records with invariants across rows, ad hoc queries, reports | a relational database | schema changes under load, connection limits |
| An aggregate read and written whole, with a shape that varies | a document store | invariants across documents, unbounded documents |
| Very high write rates, with every query known in advance | a wide-column store, DynamoDB | modeling per query, no joins, the cost of conditional writes |
| Lookups by key: sessions, counters, claims, leases | a key-value store | durability, memory, eviction |
| Full-text search, facets, relevance | a search engine, as a derived index | it is never the source of truth |
| Files, images, large payloads | object storage, with the metadata in a store | no transactions, the cost of listing, lifecycle rules |
| Measurements over time | a time-series store, or partitioned tables | retention, label cardinality |
| State that can be rebuilt, on one replica | memory, or an embedded store such as SQLite | lost on restart, one writer |
| Nothing the service must keep | no store | |

**Communication.**

- Request and response when the caller needs the answer to continue: gRPC between services you own (contracts, deadlines, streams), HTTP with JSON for browsers, partners and public APIs, GraphQL when clients compose views from many resources and you can bound the cost of a query.
- Asynchronous when the work outlives the request, fans out, or must survive the receiver's outage: a broker or a queue.
- Pushing to clients: server-sent events from server to browser, WebSockets when the browser also sends, gRPC streams between services ([streaming](streaming.md)).
- Bulk exchange with partners: files in object storage or over SFTP, with a manifest and checksums.

**Brokers.** Decide by replay (Kafka and JetStream keep a log; RabbitMQ and SQS remove a message once it is acknowledged), the scope of ordering, fan-out, routing (RabbitMQ's exchanges), throughput, retention, and who runs it. A queue the cloud provider runs costs the least attention. Redis Streams fit when Redis is already there and the volume is modest. Consumer rules are in [service-types](service-types.md#event-driven-consumers-and-workers).

**Caching.** Only for a reason: a measured or estimated load that the source cannot serve, or a latency it cannot meet. Prefer a cache in the process (per replica, small, staleness tolerated) to a shared one such as Redis or Memcached, and HTTP caching or a CDN for public content. Every cache has a freshness bound, invalidation or expiry, protection against a stampede (`golang.org/x/sync/singleflight` in the process) and the tenant in every key, and the service stays correct with it empty.

**Authentication.** Name the callers first:

- End users: tokens from the identity provider (OIDC, JWT), verified against its published keys, with issuer, audience and expiry checked (`example/orders`, `auth`).
- Services: mTLS or the platform's workload identity, or tokens from the mesh.
- Partners: API keys stored hashed, or OAuth client credentials.
- Webhooks: an HMAC over the timestamp and the raw body, a short tolerance for the timestamp and a constant-time comparison.
- Operators: single sign-on in front of the admin tools.

The service verifies credentials, and issues them only if it is the identity provider. Whatever the mechanism, it ends in an `auth.Verifier` result: the tenant and the principal come only from verified data.

**Serialization.** Protobuf for gRPC and for events that many services consume, JSON for HTTP and partners, and Avro or protobuf with a schema registry where the platform runs one. Define how the format evolves: additive changes only, readers ignore unknown fields, and decoders are bounded in size and depth. A binary or custom format needs a reason.

**Libraries and frameworks.** The standard library first. Take a library for real complexity: drivers, protocol clients, cloud SDKs, cryptography. Check that it is maintained, its license, its own dependencies, its vulnerability history (`govulncheck`) and that it fits the layers. A framework that owns `main`, routing and storage at once fights the skeleton: use its parts inside adapters, or leave it out. ORM models and generated types, such as sqlc's or protobuf's, stay inside adapters.

**Observability.** Follow the platform. `log/slog` is the logging API whatever the backend, and metrics and traces go through OpenTelemetry or the platform's client, with bounded labels. Add what operators need for this type of service: the age of the backlog for a consumer, the last successful run for a job.

**Concurrency and coordination.** SKILL.md §9 lists the models inside one process. Across replicas:

- One runner at a time: the scheduler's guarantee is a hint, not a proof. A Kubernetes CronJob can start two runs or none, so every run is safe to repeat and claims its work.
- Partitioned work: let the broker assign partitions (Kafka consumer groups), or claim ranges with conditional writes.
- Exclusive work: a lease with a fencing token, held in the store that holds the data it protects.

**Deployment and runtime.** Containers on Kubernetes (probes, grace period, resource limits), serverless functions, scheduled jobs, a command-line tool or a single VM. The choice changes `cmd` and the inbound adapter, never the inner layers. For a function, the handler is the inbound adapter, `application` builds the dependencies once per instance, and the platform decides when instances stop and retries failed invocations, so every invocation is safe to repeat. Use the platform's deployment tooling; one service is no reason for a new tool.

**No infrastructure at all.** A computation over its input needs no store, broker or remote call, like `example/thumbnails`. Add none until a requirement asks for one.

## A technology new to the codebase

- Read the client library's API for the version you pin (`go doc`, its changelog), not from memory: APIs change between major versions.
- Prove the adapter against a real instance, such as a container, an embedded server, an emulator or a provider's sandbox, including the failure that its guarantee depends on.
- Say what you did not verify.

## Recording the decision

One line per choice, in the answer or the design note ([system-design](system-design.md)): the choice, the requirement that selected it, the alternative you rejected and why, and what would change it.

> **Broker: RabbitMQ.** The platform runs it, and per-message acknowledgment with a dead-letter exchange covers the retries. Not Kafka: nothing needs replay or partitioned throughput. Revisit if another team needs to replay the history.

> **Cache: none.** At the expected 300 reads/s the store answers within the 100 ms budget. Revisit if p99 latency passes 60 ms.
