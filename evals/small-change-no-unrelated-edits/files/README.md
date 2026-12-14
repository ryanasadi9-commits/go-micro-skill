# catalog search

Finds products by title or brand for the shop's search box. The catalog is loaded from a JSON file at startup and never changes while the service runs.

## Run and test

```sh
CATALOG_FILE=catalog.json go run ./cmd/search   # listens on :8080
go test ./...
```

## Search

`GET /v1/products?q=lamp` returns matches sorted by SKU. The contract is [api/openapi.yaml](api/openapi.yaml).

| Parameter | Default | Meaning |
|---|---|---|
| `q` | empty: every product | text to find in the title or the brand, ignoring case |
| `page_size` | 20 | products per page, from 1 to 100 |
| `offset` | 0 | matches to skip; pass `next_offset` from the previous page |

A response carries `next_offset` while another page exists. A parameter out of range answers 400 with reason `INVALID_PAGE_SIZE` or `INVALID_OFFSET`.
