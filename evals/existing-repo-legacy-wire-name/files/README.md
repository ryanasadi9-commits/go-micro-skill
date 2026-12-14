# shipping

Books consignments for carriage and tracks them until they are delivered. Partners call the HTTP API and receive our events; the warehouse scanners call the pickup route.

## Run and test

```sh
go run ./cmd/shipping   # listens on :8080
go test ./...
```

## API

| Route | Does |
|---|---|
| `POST /v1/consignments` | book a consignment with `reference` and `address`; answers 201 |
| `GET /v1/consignments/{id}` | read a consignment |
| `POST /v1/consignments/{id}/pickup` | the carrier picked it up: BOOKED to IN_TRANSIT; a repeat changes nothing |

A consignment is `{"consignment_id", "reference", "address", "status", "booked_at", "picked_up_at"}`. Errors are `{"error": {"reason", "message"}}` with reasons `INVALID_BODY`, `INVALID_CONSIGNMENT`, `CONSIGNMENT_NOT_FOUND` and `INVALID_STATUS`.

## Events

Partners receive `consignment.booked` and `consignment.picked_up`, each `{"type", "consignment_id", "tenant_id", "status", "at"}`.
