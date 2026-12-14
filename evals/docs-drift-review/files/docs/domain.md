# Orders: domain

## Glossary

| Term | Meaning | In code | On the wire |
|---|---|---|---|
| Order | A customer's request to buy items. | `order.Order` | `order_id` |
| Item | One SKU and its quantity. An order holds 1 to 50 items (`MaxItems`). | `order.Item` | `items` |
| Quantity | The units of one SKU in an item, from 1 to 1000 (`MaxQuantity`). | `Item.Quantity` | `quantity` |
| Place | Create an order in status PLACED, once the payment is authorized. | `PlaceOrder` | `POST /v1/orders` |
| Cancel | Move a PLACED order to CANCELLED. Cancelling never deletes. | `CancelOrder` | `POST /v1/orders/{id}/cancel`; before v2, `POST /v1/orders/{id}/void`, which still works and is deprecated |
| Authorization | The payment provider's hold on the order's amount, made before the order is stored. | `Payments.Authorize` | the provider's `POST /v2/authorizations` |

## Statuses

PLACED, then CANCELLED. CANCELLED is final.
