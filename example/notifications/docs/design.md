# Notifications: design

The design note of the service: what it must do, the guarantees and how each step keeps them, and why it uses what it uses. The targets are *assumptions*, because the example has no real workload.

## Requirements

- **Does:** sends one email for each `notifications.requested` event, through a mail provider's HTTP API.
- **Invariant:** a redelivered or republished event sends nothing twice. Where the service cannot rule a second email out, because an earlier send's outcome is unknown and the provider would no longer recognize a repeat, it sends nothing and leaves the decision to an operator.
- **Targets (assumed):** delivery within minutes. An outage of the provider delays mail: a short one is ridden out by the retries, and a longer one ends in dead letters that an operator recovers.

## Boundaries and data

- **Owns** the delivery records. **Depends on** the platform's `NOTIFICATIONS` stream and the mail provider. **Publishes** only copies of dead letters.
- The records hold the delivery key and the provider's reference, never message content. The provider renders the templates, so this service never sees a finished message.

## Interfaces

A JetStream pull consumer and no network server. The trust boundary is the broker: whoever may publish on the subject is trusted, so the subject's permissions are part of the design. [events.md](events.md) is the producers' contract.

## Load

Unknown: the example has no workload. A worker handles one event at a time, and an attempt takes about one round trip to the provider, so a replica delivers about `CONSUMER_WORKERS` divided by the provider's latency per second, such as 80 a second for 8 workers and 100 ms. Replicas share the durable consumer, so more of them deliver more.

## Guarantees and failures

| Step | Guarantee and retry behavior | Failure and recovery |
|---|---|---|
| Claim | A conditional create in a key-value bucket with a 30 s lease; a second worker sees the claim in force. The first claim also records the first send, its time and provider, under a key that outlives every claim | Claim in force: retry later. Delivery already recorded: acknowledge and stop. |
| Before a repeat | Sent only through the first send's provider, and within its 24 h window less the 10 s send timeout and a minute of clock skew | Otherwise `OUTCOME_UNKNOWN`: dead-lettered without a send, for an operator who can ask the provider |
| Send | The delivery key is the provider's idempotency key, which it honors for 24 h | Busy, failing or unreachable: retry with backoff from 1 s, doubling up to 5 min, with full jitter, honoring `Retry-After`. A refusal is dead-lettered. |
| Record | Completed with a revision check, so a stale owner cannot record | Lost claim: the next attempt sends again with the same key, and the provider deduplicates |
| Crash after the send | The lease ends and the event is redelivered; the first send stays recorded | The provider deduplicates the second send, inside its window |
| Downtime of the service, the broker or the provider longer than the window | An event never sent is sent whenever it arrives, however late; one with an earlier send is not repeated | `OUTCOME_UNKNOWN` dead letters |
| Malformed event, or the last of 8 attempts | | Copied to the dead-letter subject, then ended |
| The dead-letter copy fails | Each redelivery copies again after a backoff and never sends: the attempts stay at 8 | `ATTEMPTS_EXHAUSTED` once a copy succeeds |
| Broker gone for good | | `Run` returns an error and the process exits |

With 8 attempts, the waits between them add up to at most about two minutes, unless the provider asks for longer. That is the outage the service rides out without help.

**What is and is not guaranteed.** At most one email per event, as far as the recipient can tell, under four conditions: the provider keeps keys for 24 h, the clocks agree within a minute, every copy of an event arrives within `DELIVERY_RETAIN` (7 days) of its first send, and the bucket survives. Delivery is not guaranteed: a dead letter is an email not yet sent, and `OUTCOME_UNKNOWN` prefers a possibly missing email to a possible duplicate, because only the provider can tell which it would be.

## Security

- The API key is a `config.Secret`: no log line, error or formatted configuration shows it.
- The provider's explanation of a refusal may quote the message, so the mail client keeps only the status code.
- The client follows no redirect, which would otherwise carry the API key to another host.

## Technology

- NATS JetStream for the events, which the platform is assumed to run.
- A NATS key-value bucket for claims and records: its conditional create and per-key TTL give the claim without a database. [ADR 0001](adr/0001-nats-kv-for-delivery-records.md) records why, and what would change it.
- The provider's HTTP API, because it deduplicates by idempotency key.

## Patterns

- **Idempotent consumer:** claim, act, record, with the provider's idempotency key covering the gap between acting and recording.
- **Retry with exponential backoff and full jitter**, and a **dead-letter channel** for what cannot succeed.
- **Anti-corruption layer:** the mail client turns the provider's status codes into the error kinds of the port.
- **Not used:** an outbox, because no state change has to be published.

## Time budget

The time limits nest, and startup checks all of them: mail timeout 10 s < handling 20 s < lease 30 s < acknowledgment wait 60 s, and 8 × (60 s + 5 min) stays inside the 24 h window less the send timeout and a minute, where the service stops repeating sends. Each limit says why in [operations.md](operations.md#configuration).

## Mapping to the skeleton

| In the design | In the code |
|---|---|
| The consumer | `pkg/jetconsumer` acknowledges, retries and dead-letters; `internal/adapter/inbound/consumer` says what an event means |
| Deliver a notification | `commands.NotificationCommands.DeliverNotification`, `service.NotificationService` |
| The invariant | `repository.DeliveryRepository`, its contract suite `repositorytest.DeliveryRepository`, and `natskv` |
| Where a repeat is safe | `service.Limits`, `configs.Mail.ResendWithin`, `client.MailClient.Provider` |
| Sending mail | `client.MailClient`, its contract suite `clienttest.MailClient`, `mailclient`, and the provider's HTTP API in `pkg/mailapi` |
| The time budget | `configs.Config.validate` |

## Open questions and assumptions

- The provider's idempotency window of 24 h comes from its documentation and cannot be tested here. So does the assumption that the clocks agree within a minute, which needs NTP on every host.
- After the window, the service treats every earlier send as possibly delivered, even one that never left, such as a refused connection. Telling those apart would spare operators some `OUTCOME_UNKNOWN` dead letters, at the price of classifying every failure of every provider; nothing here needs it yet.
- Should a longer provider outage be ridden out? Raising `CONSUMER_MAX_ATTEMPTS` does it, at the price of later dead letters for events that cannot succeed.
- There are no metrics yet ([operations.md](operations.md#logs)).
