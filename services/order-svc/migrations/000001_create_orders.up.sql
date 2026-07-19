CREATE TABLE orders (
    id           text PRIMARY KEY,
    customer_id  text NOT NULL,
    amount_cents bigint NOT NULL,
    status       text NOT NULL,
    payment_id   text,
    created_at   timestamptz NOT NULL DEFAULT now()
);
