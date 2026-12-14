# links

Short links for our partners. Partners create links with their API key; anyone can follow a link.

- `POST /v1/links` with `X-API-Key` and `{"url": "https://..."}` creates a link and returns `{"code": "...", "url": "..."}`.
- `GET /{code}` redirects to the link's URL.

## Running

It runs as 4 replicas behind the load balancer. Redis (our managed Redis, with a replica) is its only datastore.

| Variable | Default | Meaning |
|---|---|---|
| `ADDR` | `:8080` | listen address |
| `REDIS_ADDR` | `localhost:6379` | Redis address |
| `API_KEYS` | | comma-separated partner keys, as `partner:key` |

## Tests

`go test ./...` runs the handler tests against an in-memory store.
