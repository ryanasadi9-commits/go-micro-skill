-- Orders are tenant-owned: tenant_id leads every key, and child rows
-- reference the parent through (tenant_id, order_id), so an item can never
-- point at another tenant's order.
CREATE TABLE orders (
    tenant_id   text        NOT NULL,
    id          text        NOT NULL,
    customer_id text        NOT NULL,
    status      text        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT orders_pk PRIMARY KEY (tenant_id, id),
    CONSTRAINT orders_status_check CHECK (status IN ('PLACED', 'PAID', 'CANCELLED'))
);

CREATE TABLE order_items (
    tenant_id text    NOT NULL,
    order_id  text    NOT NULL,
    position  integer NOT NULL,
    sku       text    NOT NULL,
    quantity  integer NOT NULL,
    CONSTRAINT order_items_pk PRIMARY KEY (tenant_id, order_id, position),
    CONSTRAINT order_items_order_fk FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id),
    CONSTRAINT order_items_quantity_check CHECK (quantity > 0)
);

-- One row per claimed idempotency key. result is set in the same
-- transaction as the work it records.
CREATE TABLE idempotency_keys (
    tenant_id   text        NOT NULL,
    scoped_key  text        NOT NULL,
    fingerprint text        NOT NULL,
    result      jsonb,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT idempotency_keys_pk PRIMARY KEY (tenant_id, scoped_key)
);

-- Supports deleting keys older than the retry window in bounded batches.
CREATE INDEX idempotency_keys_created_at_idx ON idempotency_keys (created_at);
