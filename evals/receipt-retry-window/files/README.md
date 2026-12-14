# receipts

Sends the receipt email of each order. It consumes `receipts.requested` from the broker and sends through the configured mail provider.

## Guarantees

Every receipt is sent exactly once:

- The store records each delivery, so a redelivered message sends nothing.
- A failed send is retried for about three days (`internal/config`), which rides out long provider outages.
- The provider ignores a repeat of an idempotency key it saw in the last 24 hours, so a retry after a lost response sends nothing twice.

## Configuration

| Variable | Meaning |
|---|---|
| `MAIL_PROVIDER` | `mailer` (default) or `backupmail`. Operations switch to `backupmail` while `mailer` is down. |
| `MAIL_TIMEOUT` | How long one send may take, `10s`. |
| `DELIVERY_LEASE` | How long a claim lasts, `1m`. |

## Dead letters

After the last attempt, the message goes to `receipts.dead` with the reason. Replay it by publishing its body to `receipts.requested` again.
