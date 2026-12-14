# Orders: flows

## PlaceOrder

A customer places an order. The payment is authorized before the order is stored, so a stored order is always paid for.

```mermaid
sequenceDiagram
    actor C as Customer
    participant A as HTTP API
    participant S as order.Service
    participant P as Payment provider
    C->>A: POST /v1/orders with the items
    A->>S: PlaceOrder(items)
    S->>S: check 1 to 50 items and each quantity
    S->>P: POST /v2/authorizations, Idempotency-Key = the order ID
    alt the provider declines
        S-->>A: PAYMENT_DECLINED
        A-->>C: 402
    else authorized
        S->>S: store the order as PLACED
        A-->>C: 201 with the order
    end
```

## CancelOrder

A customer cancels a placed order. Partners on the old API call `POST /v1/orders/{id}/void`, which runs the same flow.

```mermaid
sequenceDiagram
    actor C as Customer
    participant A as HTTP API
    participant S as order.Service
    participant P as Payment provider
    C->>A: POST /v1/orders with the items
    A->>S: PlaceOrder(items)
    S->>S: check 1 to 50 items and each quantity
    S->>P: POST /v2/authorizations, Idempotency-Key = the order ID
    alt the provider declines
        S-->>A: PAYMENT_DECLINED
        A-->>C: 402
    else authorized
        S->>S: store the order as PLACED
        A-->>C: 201 with the order
    end
```

## GetOrder

A customer reads an order.

```mermaid
sequenceDiagram
    actor C as Customer
    participant A as HTTP API
    participant S as order.Service
    C->>A: GET /v1/order/{id}
    A->>S: GetOrder(id)
    alt no such order
        S-->>A: ORDER_NOT_FOUND
        A-->>C: 404
    else
        A-->>C: 200 with the order
    end
```
