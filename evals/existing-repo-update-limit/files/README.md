# wishlists

Keeps each customer's wishlists: the products they want, with a short note each. The gateway authenticates callers and passes the tenant in `X-Tenant-ID`.

## Run and test

```sh
go run ./cmd/wishlists   # listens on :8080
go test ./...
```

## Use the API

The contract is [api/openapi.yaml](api/openapi.yaml).

```http
POST /v1/wishlists/w1/items HTTP/1.1
X-Tenant-ID: acme
Content-Type: application/json

{"sku": "BOOK-42", "note": "for Ana"}
```

```http
HTTP/1.1 200 OK
Content-Type: application/json

{"wishlist_id": "w1", "items": [{"sku": "BOOK-42", "note": "for Ana"}]}
```

Adding a SKU that is already on the list changes nothing, so a retry is safe.

## Limits

| Limit | Value | Constant |
|---|---|---|
| Items per wishlist | at most 50 | `wishlist.MaxItems` |
| Characters in a note | at most 280 | `wishlist.MaxNoteRunes` |

## Errors

Errors are JSON: `{"error": {"reason": ..., "message": ...}}`. Branch on the reason; the message is for people.

| Reason | HTTP | Meaning |
|---|---|---|
| `INVALID_SKU` | 400 | The SKU is empty, longer than 64 characters or has other characters than letters, digits, `.`, `_` and `-`. |
| `NOTE_TOO_LONG` | 400 | The note is longer than the limit. |
| `WISHLIST_NOT_FOUND` | 404 | The tenant has no wishlist with this ID. |
| `WISHLIST_FULL` | 409 | The wishlist holds the maximum number of items. Remove one first. |

A full wishlist answers:

```http
HTTP/1.1 409 Conflict
Content-Type: application/json

{"error": {"reason": "WISHLIST_FULL", "message": "too many items"}}
```

`internal/httpapi/docs_test.go` fails when these tables or the contract disagree with the code.
