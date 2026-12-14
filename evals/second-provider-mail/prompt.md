---
tags: [skill-creator, change, adapters]
max_turns: 70
timeout_seconds: 1800
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

Some of our tenants must keep their data in the EU, so their receipts have to go out through Mailwave, our EU email provider, instead of Postbox. Everyone else stays on Postbox. Ops will provide the list of EU tenants as configuration.

From Mailwave's API docs:

- `POST {base}/v2/emails` with the header `X-Api-Key: <key>`
- Body: `{"recipient": "ana@example.com", "template_id": "receipt", "variables": {"order_id": "o-1", "amount_minor": "1999", "currency": "EUR"}}`
- An `X-Request-Key` header makes the call idempotent: Mailwave keeps the key for 24 hours and answers with the first email's ID again.
- `202 Accepted` with `{"email_id": "mw_7f3a"}` when it takes the email, `400` or `422` when it refuses it, and `429` or `5xx` when you should try again later.

Input files: go.mod, README.md, .golangci.yml, cmd/receipts/main.go, configs/config.go, internal/application/app.go, internal/domain/receipt.go, internal/port/inbound/commands/receipts.go, internal/port/outbound/client/mail.go, internal/service/receipts.go, internal/service/receipts_test.go, internal/adapter/inbound/httpapi/handlers.go, internal/adapter/inbound/httpapi/handlers_test.go, internal/adapter/outbound/postbox/client.go, internal/adapter/outbound/postbox/client_test.go
