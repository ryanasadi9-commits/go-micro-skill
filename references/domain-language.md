# Domain language

Read this when you name a concept, an operation, a package or a type, write or change a glossary, or touch a name that is already published. It covers finding the terms, the glossary, operation names, and vendor and legacy names. Go names and comments are in [readable-code](readable-code.md). `// ...` and `<!-- ... -->` mark omitted lines.

Contents: [find the terms](#find-the-terms) · [the glossary](#the-glossary) · [operation names](#operation-names) · [vendor and legacy names](#vendor-and-legacy-names) · [review](#review)

## Find the terms

- Collect candidate terms from the requirements, the published contracts (protobuf, OpenAPI, AsyncAPI, event schemas), the domain code and its tests, and the team's documents. Where they disagree, the published contract shows what callers already rely on, and the requirements show what the business means.
- Use one canonical term per concept within each bounded context. The same word may mean different things in two services, such as an order in sales and a work order in a warehouse; inside one service it means one thing. When two words name one concept, choose one and list the other as an alias.
- Tell apart concepts that sound alike, and give each its own term. In `example/orders`, the idempotency key is the caller's name for an intent, the scoped key is that key qualified by tenant, customer and use case, and the fingerprint is a digest of the request. In `example/notifications`, a delivery is getting one notification to the provider once, while a send is one request to the provider.
- Ask when the meaning changes behavior or a published contract: whether a cancelled order still counts toward a limit, whether "delete" removes a record or hides it, which time zone a "day" is in. Otherwise choose, and state the assumption in a line.

## The glossary

A glossary row holds the term, its meaning, its names in the code and its names on the wire and in storage. The meaning states the definition, units, bounds and other invariants, the lifecycle states (linked to their state diagram), the aliases that are not used, and the owner when another system owns the concept.

`example/orders/docs/domain.md`

```markdown
| Term | Meaning | In code | On the wire and in storage |
|---|---|---|---|
<!-- ... -->
| Status | Where an order is in its lifecycle: PLACED, PAID or CANCELLED. [flows.md](flows.md#order-lifecycle) shows the changes. | `domain.OrderStatus` | `status`; protobuf `OrderStatus` with values prefixed `ORDER_STATUS_` |
| Place | Create a new order in status PLACED. Not "create" or "submit". | `PlaceOrder` | `placeOrder`, RPC `PlaceOrder`, permission `orders.place` |
| Cancel | Move a PLACED order to CANCELLED. The order stays readable: cancelling never deletes. | `CancelOrder` | `cancelOrder`, RPC `CancelOrder`, permission `orders.cancel` |
```

- Link each important action to its use case, inbound port method, tests and public representation (route, RPC, event, permission) in a use-case table: `example/orders/docs/domain.md` has one (Business action, Use case, HTTP, gRPC, Permission, Flow, Tests). The table is where operations are bound to use cases: a cell may name several operations, a legacy one included, or none, because a use case needs one entry point of any kind, not one per transport.
- A service with a docs folder keeps the glossary in its domain page. A small service keeps it in its README (`example/thumbnails/README.md`).
- A new term enters the glossary in the change that introduces it. A term that changes meaning is a new term.

## Operation names

- Name operations for what the business does. `CancelOrder` changes the status of an order that stays readable. `DeleteOrder` would mean that the order is gone. `MakeThumbnail` says what the caller gets; `ProcessImage` says nothing.
- Give a new operation the same verb everywhere it appears: the inbound port method (`PlaceOrder`), the command and result types (`PlaceOrderCommand`), the RPC (`PlaceOrder`), the OpenAPI `operationId` (`placeOrder`), the AsyncAPI operation (`deliverNotification`), the permission (`orders.place`), the flow heading in the docs (`## PlaceOrder`), and the test names (`TestPlaceOrderAppliesTheRulesAfterTheClaim`).
- Check the binding, not the spelling. A test that calls each registered route, RPC or subject with a fake that records the command, and compares the use case that ran with the use-case table, holds the code to the table and still lets a published name differ. A test that requires equal names would fail on the first legacy name, and one that requires a route for every use case would fail on a use case served only over gRPC or by an event ([documentation](documentation.md#keep-the-docs-true)).
- Avoid verbs that hide the effect: `Process`, `Handle`, `Manage`, `Do`, `Execute`, `Update` for a specific transition. `UpdateOrder` is fine in a repository port, where it names a storage operation that the service gives a rule to.

## Vendor and legacy names

- Translate a vendor's terms in the adapter, and keep the domain's words everywhere else. A payment provider's `Void` may implement `CancelPayment` when the business effect is the same; the adapter calls `Void`, and nothing above it knows the word. In `example/notifications`, the provider's message `id` becomes the provider reference (`providerRef`) in the mail client, and the provider's status codes become `MESSAGE_REJECTED` or `UNAVAILABLE` there.
- Keep published names unless a compatible migration is requested: wire names, protobuf field numbers and names, JSON fields, routes, event subjects and headers, database tables, columns, constraints and stored enum values, permission strings, error reasons, configuration variables, metric names, and the exported API of shared Go modules. A better name for a concept changes the glossary and the code inside the service, not the published name.
- Record each published name that differs from the domain term in the glossary's wire column, with the reason, such as "RPC `VoidOrder`: the name of v1, kept for existing clients", and bind it in the use-case table to the use case it invokes. The inbound adapter maps it: its `VoidOrder` handler calls `CancelOrder`. A legacy name is one more binding: add no use case for it, and do not rename the use case to match it. `example/orders/docs/domain.md` § Published names shows the shape.
- A requested rename is a migration: add the new name beside the old one, mark the old one deprecated (`deprecated = true` in protobuf, `deprecated: true` in OpenAPI), serve both, move the callers, and remove the old name only in the next major version. Data follows expand, migrate, contract. A subject with durable consumers gets the new subject published alongside until every consumer has moved.

## Go names and comments

Go names, the shape of functions and when to write a comment are in [readable-code](readable-code.md). Domain terms decide what a name says; readable-code decides how it is spelled and when a comment is needed at all.

## Review

- One term per concept in the code, the contracts, the docs and the tests; aliases are listed and unused.
- Each new use case has the same name in its port method, contract operation, permission, flow heading and tests. Every published name, the same or not, is bound to its use case in the use-case table.
- No published name changed without a requested migration, and each legacy name is mapped in the glossary.
- The code reads without its comments ([readable-code](readable-code.md#review)).
