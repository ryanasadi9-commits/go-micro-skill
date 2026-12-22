# Notifications: operations

How to run the service and keep it healthy. [events.md](events.md#dead-letters) explains the dead-letter reasons, and [flows.md](flows.md) the steps they come from.

## Data

The service owns one NATS key-value bucket, `DELIVERY_BUCKET` (`notification_deliveries` by default). It creates the bucket at startup, or updates its settings: file storage, `DELIVERY_REPLICAS` replicas, one revision per key, and a TTL of `DELIVERY_RETAIN` for every key.

| Key | Value | Lives |
|---|---|---|
| `<tenant_id>.<event_id>` | `{"status": "SENDING"}`: a claim | until it is completed or released, or for `DELIVERY_LEASE` |
| `<tenant_id>.<event_id>` | `{"status": "SENT", "provider_ref": "msg-81c2"}`: the delivery record | `DELIVERY_RETAIN` |
| `<tenant_id>.<event_id>.first` | `{"provider": "mail.example.com", "started": "2026-03-01T09:00:00Z"}`: the first send, written by the first claim | `DELIVERY_RETAIN` from the first send, through releases and ended leases |

The records hold no message content, only the provider's reference, which the provider's support can look up. To read one:

```sh
nats kv get notification_deliveries acme.order-N7QK4XW2-shipped
```

There is nothing to back up or migrate. If the bucket is lost, a republished event is sent again, and so is an event whose earlier send had an unknown outcome: within the provider's idempotency window the provider recognizes the key, after it the recipient may get a second email.

The streams are the platform's. The service creates or updates its durable consumer, `CONSUMER_DURABLE` on `CONSUMER_STREAM`, with explicit acknowledgment and an acknowledgment wait of `CONSUMER_ACK_WAIT`, and publishes dead letters on `CONSUMER_DEAD_SUBJECT`, which a stream of the platform must store. The publish carries a message ID made of the stream's name and the event's sequence number, so the stream drops a second copy of the same dead letter.

## The mail provider's API

The service uses one provider. This is the API as `pkg/mailapi` calls it for the adapter in `internal/adapter/outbound/mailclient`; a real provider's API differs, and its adapter translates. `POST {MAIL_BASE_URL}/v1/messages` with the API key as a bearer token, the delivery key as `Idempotency-Key`, and `{"to", "template", "params"}` as JSON. The client follows no redirect. It reads the answer like this, and [events.md](events.md#dead-letters) says which reasons are retried:

| Provider answer | Reason |
|---|---|
| 200 | none: the delivery is recorded with the `id` of the answer |
| 400, 404, 413, 422 | `MESSAGE_REJECTED` |
| 409 | `UNAVAILABLE`: the first request with the key is still running |
| 429, 503 | `UNAVAILABLE`, retried no sooner than `Retry-After` |
| 500, 502, 504 | `UNAVAILABLE` |
| 401, 403 | `INTERNAL`: the API key is wrong or revoked |

A 2xx answer without a readable `id`, a timeout and a broken connection are `UNAVAILABLE` too: the retry sends with the same key. Any other status is `INTERNAL`.

## Configuration

All settings are environment variables. An empty variable counts as unset.

| Variable | Default | Meaning |
|---|---|---|
| `NATS_URL` | required | The broker's URL. |
| `NATS_CREDS_FILE` | none | A credentials file for the broker. The file holds the secret; its path is no secret. |
| `CONSUMER_STREAM` | `NOTIFICATIONS` | The stream that holds the events. |
| `CONSUMER_DURABLE` | `notifications` | The durable consumer's name. |
| `CONSUMER_SUBJECT` | `notifications.requested` | The subject of the events. |
| `CONSUMER_DEAD_SUBJECT` | `notifications.dead` | The subject of the dead letters. Must differ from `CONSUMER_SUBJECT`. |
| `CONSUMER_WORKERS` | `8` | How many events are handled at once. |
| `CONSUMER_ACK_WAIT` | `1m` | How long the broker waits for an answer before it delivers the event again. |
| `CONSUMER_HANDLE_TIMEOUT` | `20s` | How long one attempt may take. Must be shorter than `CONSUMER_ACK_WAIT`. |
| `CONSUMER_MAX_ATTEMPTS` | `8` | The attempts before an event is dead-lettered, at most 100. |
| `CONSUMER_RETRY_BASE` | `1s` | The first retry delay, which doubles with each attempt. |
| `CONSUMER_RETRY_MAX` | `5m` | The longest retry delay. |
| `MAIL_BASE_URL` | required | The provider's API: an http or https URL without a query, fragment or credentials. |
| `MAIL_PROVIDER` | the host of the base URL, such as `mail.example.com` | The provider account whose idempotency keys protect the deliveries. Change it whenever `MAIL_BASE_URL` or `MAIL_API_KEY` moves to another account: deliveries whose first send went to the old one are then dead-lettered as `OUTCOME_UNKNOWN` instead of being sent twice. |
| `MAIL_API_KEY` | required, secret | The provider's API key. |
| `MAIL_TIMEOUT` | `10s` | How long one request to the provider may take. Must be shorter than `CONSUMER_HANDLE_TIMEOUT`. |
| `MAIL_IDEMPOTENCY_WINDOW` | `24h` | How long the provider remembers an idempotency key, from its documentation. |
| `DELIVERY_BUCKET` | `notification_deliveries` | The key-value bucket of claims and records. |
| `DELIVERY_REPLICAS` | `3` | The bucket's replicas. At most the number of JetStream servers. |
| `DELIVERY_LEASE` | `30s` | How long a claim lasts. At least 1 s, and longer than `CONSUMER_HANDLE_TIMEOUT`. |
| `DELIVERY_RETAIN` | `168h` (7 days) | How long a delivery record lasts, and so how late a republished event is still recognized. Longer than `DELIVERY_LEASE`. |

The time limits nest, and startup refuses a configuration that breaks them: `MAIL_TIMEOUT` < `CONSUMER_HANDLE_TIMEOUT` < `DELIVERY_LEASE`, `CONSUMER_HANDLE_TIMEOUT` < `CONSUMER_ACK_WAIT`, and `CONSUMER_MAX_ATTEMPTS` × (`CONSUMER_ACK_WAIT` + `CONSUMER_RETRY_MAX`) < `MAIL_IDEMPOTENCY_WINDOW` − `MAIL_TIMEOUT` − 1 minute, so that an event's ordinary retries end while the provider still recognizes its key. The service checks the window itself before every repeat, whatever delayed it: this check only keeps the ordinary retries from reaching it.

### Secrets

`MAIL_API_KEY` is held as a secret: formatting the configuration prints it redacted, and no log line or error contains it. The broker's credentials stay in the file that `NATS_CREDS_FILE` names.

## Startup and shutdown

- **Startup** loads and validates the configuration, connects to the broker, creates or updates the bucket and the durable consumer, then starts `CONSUMER_WORKERS` workers. The streams must exist already. Any failure stops the process with exit code 1 and the log line `notifications stopped`, whose `error` says which step failed: `load config:`, `invalid config:`, `connect to NATS:`, `start JetStream:`, `create delivery bucket` or `create consumer`.
- **Health:** the service serves no network port, so there are no probes. While the broker is unreachable, the client reconnects every 2 s, 60 times; then the process exits with code 1 and the platform restarts it. An outage therefore shows as restarts. *Limitation:* a process that hangs without exiting is not detected. *Proposed improvement:* a liveness file that each worker touches, read by an exec probe.
- **Shutdown** starts at SIGTERM or SIGINT. The workers stop fetching, finish the events in hand within `CONSUMER_HANDLE_TIMEOUT`, and the process exits 0. The platform's termination grace period must exceed `CONSUMER_HANDLE_TIMEOUT`. A second signal kills the process at once: an event in hand returns after `CONSUMER_ACK_WAIT`, and its retry sends with the same idempotency key.

## Logs

JSON lines on standard output. A successful delivery is not logged. Lines about one event carry `stream_seq` and `attempt`.

| Message | Level | Fields | When |
|---|---|---|---|
| `message failed, will retry` | WARN, or ERROR for `INTERNAL` | `reason`, `retry_in`, `error` | an attempt failed and the event will be tried again |
| `message dead-lettered` | ERROR | `reason`, `error` | the event was copied to the dead-letter subject |
| `dead-letter publish failed, will retry` | WARN | `reason`, `error`, `publish_error` | the copy failed, so the event stays |
| `handler panic` | ERROR | `panic_type`, `stack`, and `panic` only for a runtime error | a panic, handled like any failure. Any other panic value may hold the recipient or the parameters, so it is never logged. |
| `ack failed`, `nak failed`, `term failed` | WARN | `error`, `nak_error` or `term_error` | the broker missed an answer; the event returns after `CONSUMER_ACK_WAIT` |
| `fetch failed` | WARN | `error` | fetching failed while the client reconnects |
| `message without metadata` | ERROR | `error` | a message that did not come from JetStream: a bug |
| `broker disconnected`, `broker reconnected`, `broker error` | WARN, INFO, WARN | `error` | the connection's state changed |
| `notifications stopped` | ERROR | `error` | startup failed, or the broker was gone for good; the process exits 1 |

*Limitation:* there are no metrics and no traces. *Proposed improvement:* count deliveries by outcome and dead letters by reason, and export the consumer's pending count, which shows a backlog before anyone complains.

## Troubleshooting

| Symptom | Likely cause | What to do |
|---|---|---|
| Dead letters with `UNAVAILABLE` | A provider outage longer than the retries, which wait about two minutes in all with the defaults | Check the provider's status, then [recover the dead letters](#dead-letter-recovery). To ride out longer outages, raise `CONSUMER_MAX_ATTEMPTS`: startup checks that the retries still end inside the provider's idempotency window. |
| Dead letters with `OUTCOME_UNKNOWN` | A repeat came too late for the provider to recognize: a recovery after the window, downtime of the service or the broker longer than it, or a change of `MAIL_PROVIDER` | Ask the provider about each key, then [recover](#dead-letter-recovery) the ones it never sent. |
| Dead letters with `ATTEMPTS_EXHAUSTED`, and `dead-letter publish failed` warnings before them | The dead-letter stream was missing or unavailable when the last attempt failed | Make sure the platform's dead-letter stream stores `CONSUMER_DEAD_SUBJECT`, then handle each as the last attempt's reason in its log lines says. |
| `message failed, will retry` at ERROR with `mail provider answered 401` or `403` | A wrong or revoked `MAIL_API_KEY` | Fix the key and restart. The events that ran out of attempts are dead letters with `INTERNAL`: recover them. |
| Dead letters with `MESSAGE_REJECTED` | A template the provider does not have, or a recipient it refuses | Fix it at the provider or in the producer, then recover. |
| Dead letters with an `INVALID_` reason or `MALFORMED_EVENT` | A producer publishes events that break the contract | Tell the producer's owners, with the dead letter. |
| `DELIVERY_IN_PROGRESS` retries for one event | A worker died while it held the claim | Nothing: the lease frees it within `DELIVERY_LEASE`. |
| The process restarts with `consume notifications.requested: nats: connection closed` | The broker was unreachable for two minutes | Check the broker and the network path to it. |
| Startup fails with `create consumer` | The stream is missing, or the credentials may not create consumers | Create the stream, or fix the account's permissions. |
| Startup fails with `create delivery bucket` | Fewer JetStream servers than `DELIVERY_REPLICAS`, or no permission | Lower `DELIVERY_REPLICAS` or fix the permissions. |
| Events pile up in the stream | Too few workers for the load, or a slow provider | Raise `CONSUMER_WORKERS`, or add replicas of the service: they share the durable consumer. |

With the defaults, the 7 waits between 8 attempts are chosen at random below 1 s, 2 s, 4 s and so on up to 64 s, so they add up to at most about two minutes, plus the attempts themselves. A provider's `Retry-After` can stretch a wait up to `CONSUMER_RETRY_MAX`. The waits reach `CONSUMER_RETRY_MAX` only from the tenth attempt on.

## Dead-letter recovery

1. Read the dead letters. Their headers name the reason and the original sequence number. In the platform's dead-letter stream (`NOTIFICATIONS_DEAD` in the tests):

   ```sh
   nats stream view NOTIFICATIONS_DEAD
   ```

2. Fix the cause, as the [reasons table](events.md#dead-letters) says. Publishing an event again never makes the service repeat a send the provider would not recognize: within the window the key protects it, and after it the event returns as `OUTCOME_UNKNOWN`.
3. For `OUTCOME_UNKNOWN`, ask the provider whether it sent a message with the idempotency key `tenant_id.event_id`. If it did, delete the dead letter: the recipient has the email. If it did not, delete the record of the first send, so that the service sends it anew:

   ```sh
   nats kv del --force notification_deliveries acme.order-N7QK4XW2-shipped.first
   ```

4. Publish the payload again, unchanged unless the reason says to correct it, and wait for the acknowledgment:

   ```sh
   nats pub --jetstream notifications.requested "$PAYLOAD"
   ```

5. Delete the dead letter once its event is delivered. An event that was delivered after all is acknowledged without a send, so publishing one twice by mistake does no harm.

## Deployment and rollback

Several replicas share the durable consumer: the broker hands each event to one of them. A rollback is a redeploy of the previous version. The consumer's and the bucket's settings follow the running version, and nothing else is stored. A version older than the first-send record ignores it, and repeats a send after the window again. *Assumption:* this repository holds no deployment manifests, so the grace period, the broker credentials and the streams are set where the service is deployed.
