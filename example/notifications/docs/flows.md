# Notifications: flows

How a delivery runs, and the states a delivery and a message pass through. [events.md](events.md) is the producer's view, and [design.md](design.md) explains why it works this way.

## DeliverNotification

```mermaid
sequenceDiagram
    participant B as NOTIFICATIONS stream
    participant C as consumer
    participant S as NotificationService
    participant D as domain
    participant R as natskv
    participant M as mailclient
    participant P as Mail provider
    B->>C: the event, attempt n
    C->>C: decode it, or MALFORMED_EVENT
    C->>S: DeliverNotification
    S->>D: Check(notification)
    D-->>S: nil, or an INVALID_ reason
    S->>M: Provider(notification)
    S->>R: Claim(key, DELIVERY_LEASE, this attempt)
    R-->>S: the claim and the first send, ALREADY_DELIVERED or DELIVERY_IN_PROGRESS
    S->>S: a repeat to another provider or after the window: Release(claim), OUTCOME_UNKNOWN
    S->>M: Send(notification)
    M->>P: POST /v1/messages with the Idempotency-Key
    P-->>M: the message ID, or a failure
    M-->>S: the provider reference, MESSAGE_REJECTED or UNAVAILABLE
    S->>R: Complete(claim, reference), or Release(claim) after a failed send
    S-->>C: done, or the error
    C->>B: Ack, retry after a backoff, or dead-letter and end
```

1. A worker of the consumer fetches one event when it is free, so no event waits in a buffer while its acknowledgment time runs. Handling it gets `CONSUMER_HANDLE_TIMEOUT`, and a shutdown does not cut it short: a send stopped halfway leaves its outcome unknown.
2. The consumer decodes the JSON. An event that cannot be read, or one larger than 64 KiB, is `MALFORMED_EVENT`.
3. The service builds the notification, which checks every field: `INVALID_ID`, `INVALID_RECIPIENT`, `INVALID_TEMPLATE` or `INVALID_PARAMS`. Nothing is claimed for an invalid event.
4. It claims the delivery key, `tenant_id.event_id`, for `DELIVERY_LEASE`. A record of the key means a copy of an event that was delivered: the service returns at once and the consumer acknowledges. A claim in force means another worker is sending: `DELIVERY_IN_PROGRESS`, retried later. The first claim records this attempt as the first send; a later one returns the first send.
5. If the first send went to another provider, or began longer ago than `MAIL_IDEMPOTENCY_WINDOW` less `MAIL_TIMEOUT` and a minute, the provider would not recognize a repeat: the service releases the claim and fails with `OUTCOME_UNKNOWN`, without sending.
6. It sends through the mail client, with the delivery key as the idempotency key. If the send fails, it releases the claim so that the retry need not wait for the lease.
7. It completes the claim with the provider reference. The completion checks the claim's revision, so a worker whose lease ran out cannot record: `CLAIM_LOST`, and the retry sends again with the same key, which the provider answers with the first message.
8. The consumer settles the event: it acknowledges it, schedules a retry with backoff, or copies it to `notifications.dead` and ends it. The copy comes first: if it fails, the event is tried again rather than lost, and past its last attempt it is only copied, never sent.

### Failures and what happens

| Step | Failure | What happens |
|---|---|---|
| Decode or validate | `MALFORMED_EVENT`, an `INVALID_` reason | dead-lettered at the first attempt |
| Claim | `DELIVERY_IN_PROGRESS`, or the store unavailable | retried with backoff |
| Before a repeat | `OUTCOME_UNKNOWN`: another provider, or after the window | the claim is released and the event dead-lettered without a send |
| Send | `MESSAGE_REJECTED` | the claim is released and the event dead-lettered |
| Send | the provider busy, down or slow: `UNAVAILABLE` | the claim is released, and the event retried no sooner than the provider's `Retry-After` |
| Send | the API key refused, or a panic: `INTERNAL` | retried, logged at ERROR, dead-lettered after the last attempt |
| Record | `CLAIM_LOST`, or the store unavailable | retried; the retry sends with the same key and the provider sends nothing twice |
| The worker dies mid-send | the lease ends the claim, and the broker redelivers after `CONSUMER_ACK_WAIT` | the next attempt sends with the same key |
| Dead-letter copy | the publish fails | the event returns after a backoff and is handled again; past the last attempt it is only copied, as `ATTEMPTS_EXHAUSTED` |
| Any | the last of `CONSUMER_MAX_ATTEMPTS` attempts fails | dead-lettered with the last attempt's reason |

## Delivery lifecycle

A delivery key in the bucket holds a claim while a worker sends, then the record. Beside it, `tenant_id.event_id.first` holds the first send from the first claim until `DELIVERY_RETAIN` passes, through every release and ended lease:

```mermaid
stateDiagram-v2
    [*] --> SENDING: Claim
    SENDING --> SENT: Complete
    SENDING --> [*]: Release, or the lease runs out
    SENT --> [*]: DELIVERY_RETAIN passes
```

A key that is gone can be claimed again. Once the record and the first send are gone, a republished event is a new notification and is sent again.

## Message lifecycle

An event in the `NOTIFICATIONS` stream, from the broker's side:

```mermaid
stateDiagram-v2
    [*] --> Pending: published
    Pending --> InHand: fetched by a worker
    InHand --> Acknowledged: sent, or found sent before
    InHand --> Pending: a failure that may pass, after the backoff
    InHand --> Pending: no answer within CONSUMER_ACK_WAIT
    InHand --> DeadLettered: a failure that cannot pass, or the last attempt
    Acknowledged --> [*]
    DeadLettered --> [*]
```

Each return to `Pending` is a new attempt.
