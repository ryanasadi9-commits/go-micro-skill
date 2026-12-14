# receipts

Emails the receipt of each paid order. The checkout service calls `POST /v1/receipts` on the internal network after a payment succeeds; this service sends the email through Postbox, an email provider.

## Boundaries

- **Owns:** nothing stored. Postbox remembers each receipt's key for 24 hours, which makes a retry safe.
- **Callers:** the checkout service, on the internal network. *Assumption:* the network allows no other caller, so the API has no authentication.

## Dependencies

| Dependency | Used for | When it is unavailable |
|---|---|---|
| Postbox (`POST {POSTBOX_BASE_URL}/v1/messages`) | sending the receipt email | `503 PROVIDER_UNAVAILABLE`; the caller retries with the same order, and Postbox sends at most one email |

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `HTTP_ADDR` | `:8080` | where the API listens |
| `POSTBOX_BASE_URL` | required | Postbox's API, such as `https://api.postbox.example` |
| `POSTBOX_API_KEY` | required, secret | Postbox's API key |
| `POSTBOX_TIMEOUT` | `10s` | how long one call to Postbox may take |

## Run and test

```sh
POSTBOX_BASE_URL=https://api.postbox.example POSTBOX_API_KEY=... go run ./cmd/receipts
go test ./...
```

## Use the API

```http
POST /v1/receipts HTTP/1.1
Content-Type: application/json

{"tenant_id": "acme", "order_id": "o-1", "to": "ana@example.com", "amount_minor": 1999, "currency": "EUR"}
```

```http
HTTP/1.1 200 OK
Content-Type: application/json

{"provider_ref": "pbx-acme.o-1"}
```

| Reason | HTTP | What to do |
|---|---|---|
| `INVALID_BODY`, `INVALID_RECEIPT` | 400 | fix the request |
| `MESSAGE_REJECTED` | 400 | the provider refused the email, such as for the address: do not retry |
| `PROVIDER_UNAVAILABLE` | 503 | retry later with the same order |

## Layout

`internal/service` depends only on the port `internal/port/outbound/client.MailClient`, whose comment states what every email provider adapter must guarantee. `internal/adapter/outbound/postbox` is its one implementation, wired in `internal/application`.
