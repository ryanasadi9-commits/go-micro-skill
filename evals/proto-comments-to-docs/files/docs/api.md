# Payouts API

How client teams call the payouts service over gRPC. The contract is [`proto/payouts/v1/payouts.proto`](../proto/payouts/v1/payouts.proto).

## Authentication

Every call carries a JWT in the `authorization` metadata: `Bearer <token>`. The service checks its signature, issuer, audience and expiry, and takes the tenant from the `tenant_id` claim. A token that fails a check gets `UNAUTHENTICATED`; a valid token without the permission gets `PERMISSION_DENIED`.

## RPCs

| RPC | Request | Response |
|---|---|---|
| `CreatePayout` | `CreatePayoutRequest` | `CreatePayoutResponse` |
| `GetPayout` | `GetPayoutRequest` | `GetPayoutResponse` |

## Errors

Errors carry a `google.rpc.ErrorInfo` with domain `payouts.acme.com` and a reason. Branch on the reason, never on the message.

| Reason | gRPC | What to do |
|---|---|---|
| `INVALID_ARGUMENT` | `INVALID_ARGUMENT` | Fix the request. |
| `IDEMPOTENCY_KEY_REUSED` | `INVALID_ARGUMENT` | Use a new key for a new payout. |
| `INSUFFICIENT_BALANCE` | `FAILED_PRECONDITION` | Top up the balance, then retry with the same key. |
| `PAYOUT_NOT_FOUND` | `NOT_FOUND` | Do not retry. |
| `UNAVAILABLE` | `UNAVAILABLE` | Retry with backoff and the same key. |

## Deadlines

Set a deadline on every call. The server stops work after 5 s.
