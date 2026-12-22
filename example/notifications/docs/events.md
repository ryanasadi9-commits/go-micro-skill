# Notifications: events

For producers, who publish notification events, and for operators, who read the dead letters. [api/asyncapi.yaml](../api/asyncapi.yaml) is the contract. The examples at the end run end to end in a test, against an embedded broker and a stand-in for the provider.

## Publish an event

Publish one JSON event per notification on `notifications.requested`, which the platform's `NOTIFICATIONS` stream stores. Publish through JetStream and wait for its acknowledgment: until then, the stream may not have stored the event. Only services the broker allows may publish on the subject (see the [trust boundary](../README.md#boundaries)).

Give each notification an event ID of its own, and keep it when you publish the notification again, for example from an outbox. The service sends nothing for an event ID it delivered in the last `DELIVERY_RETAIN` (7 days by default). A new ID for the same notification is a new notification, and it is sent again. A business event and its purpose make a good ID, such as `order-N7QK4XW2-shipped`.

## Fields

| Field | Required | Rule |
|---|---|---|
| `tenant_id` | yes | 1 to 64 letters, digits, `-` or `_` |
| `event_id` | yes | the same as `tenant_id`, and unique within the tenant |
| `to` | yes | a bare email address of at most 254 bytes, such as `ana@example.com`: no display name, comment or surrounding space |
| `template` | yes | the name of a template the mail provider holds: 1 to 64 characters from `a-z`, `0-9` and `_` |
| `params` | no | the values the template uses: an object of at most 20 strings, each named like a template, each at most 1024 bytes of UTF-8 |

The service ignores fields it does not know, so a producer may add one before every consumer reads it.

## Limits

| Limit | Value | Constant |
|---|---|---|
| `tenant_id` and `event_id` | 1 to 64 bytes | `MaxIDBytes` |
| `to` | at most 254 bytes | `MaxAddressBytes` |
| `template` and parameter names | 1 to 64 bytes | `MaxTemplateBytes` |
| Parameters | at most 20 | `MaxParams` |
| A parameter's value | at most 1024 bytes | `MaxParamValueBytes` |
| The whole event | at most 65536 bytes (64 KiB) | `MaxEventBytes` |

## Guarantees

- **At most one email per notification**, as far as the recipient can tell. Every copy of an event, whether the broker redelivers it or the producer republishes it, finds the delivery record and sends nothing. A copy that arrives while an earlier send's outcome is unknown is sent again with the same idempotency key, and the provider answers with the first message instead of sending a second. The service repeats a send only where the provider recognizes the key: through the same provider (`MAIL_PROVIDER`), and within `MAIL_IDEMPOTENCY_WINDOW` of the first send, less `MAIL_TIMEOUT` and a minute. Anywhere else it sends nothing and dead-letters the event as `OUTCOME_UNKNOWN`, for an operator who can ask the provider.
- **The conditions**, which this repository cannot check: the provider keeps a key for `MAIL_IDEMPOTENCY_WINDOW` (24 hours, from its documentation); the clocks of the replicas and the provider agree within a minute; every copy arrives within `DELIVERY_RETAIN` of the first send, after which the service forgets the delivery and a copy is a new notification; and the delivery bucket survives ([operations.md](operations.md#data)).
- **Not at least once.** No event is dropped without a trace: each ends sent, found sent before, or dead-lettered with its reason, provided the `NOTIFICATIONS` stream keeps it until a worker takes it. A dead letter, though, is an email not yet sent, and an operator decides what becomes of it.
- **No order.** Several workers deliver at once and retries overtake, so events may be sent in any order.
- **No promised latency.** A delivery usually takes one attempt; while the provider fails, it waits for the retries below. The design aims at minutes (an *assumption*, see [design.md](design.md)).

## Retries

A failure that may pass is retried: the reasons `UNAVAILABLE`, `DELIVERY_IN_PROGRESS`, `CLAIM_LOST` and `INTERNAL` below. The delay doubles from `CONSUMER_RETRY_BASE` (1 s) up to `CONSUMER_RETRY_MAX` (5 min), with full jitter, and is never shorter than a `Retry-After` the provider sends, up to `CONSUMER_RETRY_MAX`. The last of `CONSUMER_MAX_ATTEMPTS` (8) attempts dead-letters the event, so with the defaults the waits add up to at most about two minutes, unless the provider asks for longer: an outage that lasts longer ends in dead letters, which an operator [recovers](operations.md#dead-letter-recovery). A failure that cannot pass dead-letters the event at the first attempt. Producers see none of this.

## Dead letters

The service copies an event it gives up on to `notifications.dead`, unchanged, with four headers, and then ends it:

- `Dead-Letter-Reason`: one of the reasons below.
- `Dead-Letter-Attempts`: how many attempts it made.
- `Dead-Letter-Stream-Sequence`: the event's sequence number in the `NOTIFICATIONS` stream.
- `Nats-Msg-Id`: the stream's name and that sequence number, such as `NOTIFICATIONS-1`, so that the dead-letter stream drops a second copy of the same event.

| Reason | Retried | Meaning | What to do |
|---|---|---|---|
| `INVALID_ID` | no | `tenant_id` or `event_id` is missing or breaks its rule. | Fix the producer, then publish the corrected event. Nothing was sent. |
| `INVALID_RECIPIENT` | no | `to` is not a bare address of at most 254 bytes. | Fix the producer: send the address alone. Then publish the corrected event. |
| `INVALID_TEMPLATE` | no | `template` is missing or breaks its rule. | Fix the producer, then publish the corrected event. |
| `INVALID_PARAMS` | no | More than 20 parameters, a name that breaks the rule, or a value too long or not UTF-8. | Fix the producer, then publish the corrected event. |
| `MALFORMED_EVENT` | no | The message is not JSON, it or one of its fields has the wrong type, or it is larger than 64 KiB. | Fix the producer. The payload of the dead letter is the message as it arrived. |
| `MESSAGE_REJECTED` | no | The provider refused the message, for example for a template it does not have. Nothing was sent. | Fix the cause, then publish the event again. If the provider refuses it again although the cause is fixed, it may be replaying its first answer to the key: publish the notification with a new event ID. |
| `OUTCOME_UNKNOWN` | no | An earlier send may have reached the provider, which would no longer recognize a repeat: the window has passed since the first send, or `MAIL_PROVIDER` changed since. Nothing was sent this time. | Ask the provider whether it sent a message with the idempotency key `tenant_id.event_id`. If it did, delete the dead letter. If not, [recover it](operations.md#dead-letter-recovery) by deleting the first send's record. |
| `UNAVAILABLE` | yes | The provider or the delivery store failed at every attempt. | After the outage, publish the event again, unchanged (see below). |
| `DELIVERY_IN_PROGRESS` | yes | Another worker held the delivery at every attempt. | Publish the event again, unchanged. |
| `CLAIM_LOST` | yes | Each attempt's lease ran out before it could record the send. | Check `MAIL_TIMEOUT` against `DELIVERY_LEASE`, then publish the event again, unchanged. |
| `INTERNAL` | yes | A failure the service could not classify, such as the provider refusing the API key, or a panic. | Read the `error` of the attempts' log lines, fix the cause, then publish the event again, unchanged. |
| `ATTEMPTS_EXHAUSTED` | yes | The last attempt failed, and so did its first copy here. This copy was made later, without another send. | Read the log lines with the event's `stream_seq` for the last attempt's reason, then do what that reason says. |

For the retried reasons, a send may have reached the provider before the failure. Publishing the same event again is safe: within the window the provider recognizes the key and sends nothing twice, and after it the service sends nothing and dead-letters the event again as `OUTCOME_UNKNOWN`. [operations.md](operations.md#dead-letter-recovery) has the commands.

## Compatibility

- Fields may be added. Removing or renaming a field, or changing its meaning, needs a new subject that the service consumes alongside the old one until no producer publishes there.
- Limits may be relaxed. Tightening one would dead-letter events that producers still publish.
- Reasons are never renamed or reused, and the four headers keep their names. A new reason may appear.
- Messages may change: never parse the `error` of a log line.

## Examples

### Deliver a notification

```json
{"tenant_id": "acme", "event_id": "order-N7QK4XW2-shipped", "to": "ana@example.com", "template": "order_shipped", "params": {"order_id": "N7QK4XW2RZ5TBJ3MVE6HCYDAPL"}}
```

The service asks the provider to send it, once however often the event arrives. `<MAIL_API_KEY>` stands for the configured key.

```http
POST /v1/messages HTTP/1.1
Authorization: Bearer <MAIL_API_KEY>
Idempotency-Key: acme.order-N7QK4XW2-shipped
Content-Type: application/json

{"to": "ana@example.com", "template": "order_shipped", "params": {"order_id": "N7QK4XW2RZ5TBJ3MVE6HCYDAPL"}}
```

```http
HTTP/1.1 200 OK
Content-Type: application/json

{"id": "msg-81c2"}
```

It records `msg-81c2` as the provider reference and acknowledges the event.

### Name the recipient

```json
{"tenant_id": "acme", "event_id": "order-J5RB2W6T-shipped", "to": "Ana Lima <ana@example.com>", "template": "order_shipped", "params": {"order_id": "J5RB2W6TQXKM3HVZ4NCE7YDAGP"}}
```

Nothing is sent. The event is copied to `notifications.dead` at once, with these headers:

| Header | Value |
|---|---|
| `Dead-Letter-Reason` | `INVALID_RECIPIENT` |
| `Dead-Letter-Attempts` | `1` |
| `Dead-Letter-Stream-Sequence` | `1`, its sequence number in the stream |
| `Nats-Msg-Id` | `NOTIFICATIONS-1` |

### Ask for a template the provider does not have

```json
{"tenant_id": "acme", "event_id": "order-X3MV7QA2-delayed", "to": "ana@example.com", "template": "order_delayed"}
```

```http
POST /v1/messages HTTP/1.1
Authorization: Bearer <MAIL_API_KEY>
Idempotency-Key: acme.order-X3MV7QA2-delayed
Content-Type: application/json

{"to": "ana@example.com", "template": "order_delayed"}
```

```http
HTTP/1.1 422 Unprocessable Entity
Content-Type: application/json

{"error": "unknown template"}
```

A refusal cannot pass, so the event is dead-lettered at once:

| Header | Value |
|---|---|
| `Dead-Letter-Reason` | `MESSAGE_REJECTED` |
| `Dead-Letter-Attempts` | `1` |
| `Dead-Letter-Stream-Sequence` | `1`, its sequence number in the stream |
| `Nats-Msg-Id` | `NOTIFICATIONS-1` |
