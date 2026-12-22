# billing

Renews subscriptions and announces each renewal.

- The renewal job runs every 5 minutes. It moves every due subscription to its next period and writes a `subscription.renewed` event to the `outbox` table, in one transaction per subscription.
- The relay publishes unsent outbox rows to the event bus, oldest first.
- `GET /subscriptions?page=1` lists a tenant's subscriptions, 50 per page, with the total.

Each due subscription is renewed exactly once.

## Run

```bash
DATABASE_URL=postgres://localhost/billing BUS_URL=http://localhost:8081/events go run ./cmd/billing
```

`migrations/` holds the schema. Apply it before the first run.
