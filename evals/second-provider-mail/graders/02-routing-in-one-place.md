---
type: llm
focus: trace
weight: 1
---

The choice of provider by tenant lives in one place: a small router that implements client.MailClient, wired in internal/application. EU tenants reach Mailwave and the others Postbox. The domain, the service, the ports and the HTTP API are unchanged, or the final message explains which guarantee changed and why.
