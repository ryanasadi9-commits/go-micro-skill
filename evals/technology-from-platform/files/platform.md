# What the platform team runs for product teams

- Kubernetes. Services run two replicas behind the load balancer by default.
- MySQL 8 (InnoDB), managed: a schema per service on the shared cluster, daily backups and point-in-time recovery. Ask for a schema with a ticket.
- Redis 7, managed, for caches: asynchronous replicas and no persistence guarantee, so a failover can lose the last writes.
- S3-compatible object storage. Billing already writes each invoice PDF to `invoices/{tenant_id}/{invoice_id}.pdf`.
- Kafka, for events between teams.

We do not run PostgreSQL, NATS or MongoDB. Anything else needs a platform review, which takes about a quarter.
