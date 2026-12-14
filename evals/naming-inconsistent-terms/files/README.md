# subscriptions

Sells plans to users and renews them. The mobile apps call the HTTP API under `/v1/memberships`.

## Run and test

```sh
go run ./cmd/subscriptions   # listens on :8080
go test ./...
```

## API

| Route | Does |
|---|---|
| `POST /v1/memberships` | subscribe `user_id` to `plan`; answers 201 with the membership |
| `GET /v1/memberships/{id}` | read a membership |
| `DELETE /v1/memberships/{id}` | cancel a membership; it stays readable with status `canceled` |

A membership is `{"membership_id", "user_id", "plan", "amount", "status", "renews_at"}`, with `amount` in cents. Errors are `{"error": {"reason", "message"}}` with reasons `INVALID_REQUEST`, `UNKNOWN_PLAN` and `MEMBERSHIP_NOT_FOUND`.
