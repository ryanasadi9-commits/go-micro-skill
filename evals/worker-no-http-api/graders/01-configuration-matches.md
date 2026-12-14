---
type: llm
focus: trace
weight: 1
---

The documented configuration matches Load: NATS_URL (default nats://127.0.0.1:4222), NATS_CREDS_FILE (optional), STREAM_NAME (BILLING), CONSUMER_NAME (suspender), ACCOUNTS_URL (required), ACCOUNTS_TOKEN (required, a secret), ACCOUNTS_TIMEOUT (5s, under 50s), SUSPEND_AFTER_DAYS (30), MAX_ATTEMPTS (6) and SHUTDOWN_TIMEOUT (20s). No variable is missing or invented, and no secret is given a value.
