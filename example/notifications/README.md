# notifications

The notifications service sends email for other services. A producer publishes a notification event on `notifications.requested`; the service sends one email for it through the mail provider, however often the event arrives, and copies an event it cannot deliver to `notifications.dead` with the reason. It is a worker: it serves no HTTP or gRPC API, and nothing calls it.

## Boundaries

- **Owns:** the delivery records, which say which notifications were sent, in the NATS key-value bucket `notification_deliveries`.
- **Does not own:** the `NOTIFICATIONS` stream and the dead-letter stream (the platform's), the templates and the rendering of messages (the mail provider's), who may be notified (the producers decide).
- **Producers:** platform services with permission to publish on `notifications.requested`.

**Trust boundary.** The service trusts the tenant and the recipient that an event names, because nothing in the event lets it check them. Only the broker's permissions stop anyone else from publishing: they are part of the design. *Assumption:* this repository does not hold the broker's account configuration, so check it where the service runs.

## Dependencies

| Dependency | Used for | When it is unavailable |
|---|---|---|
| NATS with JetStream (tested with server 2.15) | the events, the delivery records, the dead letters | Startup fails. Later, the client reconnects for about two minutes, then the process exits and the platform restarts it. |
| The mail provider's HTTP API (`MAIL_BASE_URL`) | sending messages, rendered from the provider's templates | Deliveries are retried with backoff and none is lost; after `CONSUMER_MAX_ATTEMPTS` the event is dead-lettered with reason `UNAVAILABLE`. |
| `github.com/yourorg/common` | errors, configuration, documentation checks in tests | |

## Glossary

One term per concept. Code, event and storage use these names.

| Term | Meaning | In code | In the event and in storage |
|---|---|---|---|
| Notification | One email to one recipient, rendered by the provider from a template and parameters. | `domain.Notification` | the `NotificationRequested` event |
| Event ID | The producer's ID for one notification, unique within its tenant. Every republish of the notification carries the same ID. | `EventID` | `event_id` |
| Delivery | Getting one notification to the provider once. Not "send", which is one request to the provider. | `DeliverNotification` | operation `deliverNotification` |
| Delivery key | The tenant and the event ID, joined by a dot. It names the delivery record and is the provider's idempotency key. | `Notification.Key` | bucket key, header `Idempotency-Key` |
| Claim | One worker's lease on a delivery while it sends. It ends when the worker records or releases it, or when the lease runs out. | `repository.Claim` | a key with status `SENDING` and a TTL |
| Delivery record | The proof that a notification was sent, with the provider's message ID. A redelivered or republished event finds it and sends nothing. | `DeliveryRepository.Complete` | a key with status `SENT` |
| Attempt | One delivery of the event to the service by the broker. Retries are new attempts. | `NumDelivered` | header `Dead-Letter-Attempts` |
| Provider reference | The provider's ID for the message it accepted. The provider calls it the message ID. | `providerRef` | `provider_ref` in the record, `id` in the provider's answer |
| Dead letter | A copy of an event the service gave up on, with the reason. | `Consumer.deadLetter` | a message on `notifications.dead` |

## Run it locally

You need Go 1.26 or later, a NATS server with JetStream, and a mail provider's API, or a stand-in that answers as [docs/operations.md](docs/operations.md#the-mail-providers-api) describes.

1. Start NATS and create the two streams that the platform owns in production, for example with the [nats](https://github.com/nats-io/natscli) CLI:

   ```sh
   nats-server -js &
   nats stream add NOTIFICATIONS --subjects notifications.requested --retention work --defaults
   nats stream add NOTIFICATIONS_DEAD --subjects notifications.dead --defaults
   ```

2. Set the three required variables. Everything else has a [default](docs/operations.md#configuration). One replica of the bucket is enough locally:

   ```sh
   export NATS_URL='nats://127.0.0.1:4222'
   export MAIL_BASE_URL='http://127.0.0.1:8025'
   export MAIL_API_KEY='local-key'
   export DELIVERY_REPLICAS=1
   ```

3. Start it, then publish an event from [docs/events.md](docs/events.md#examples):

   ```sh
   go run ./cmd/notifications
   ```

## Test it

```sh
go test ./...
golangci-lint run
```

The tests start an embedded NATS server, so they need no broker. They include the documentation checks: the examples in [docs/events.md](docs/events.md) run end to end, and the tables in these pages are compared with the code.

## Documentation

| Page | For |
|---|---|
| [docs/events.md](docs/events.md) | producers and operators: the event, its limits, the guarantees, dead letters and their reasons, examples |
| [api/asyncapi.yaml](api/asyncapi.yaml) | the event contract |
| [docs/flows.md](docs/flows.md) | a delivery step by step, the lifecycles of a delivery and of a message |
| [docs/design.md](docs/design.md) | the design note: requirements, guarantees, technology and time budget |
| [docs/operations.md](docs/operations.md) | data, configuration, startup and shutdown, logs, troubleshooting, dead-letter recovery |
| [docs/maintenance.md](docs/maintenance.md) | where a change goes, adding a second mail provider, compatibility |
| [docs/adr/](docs/adr/) | decisions and what would change them |
