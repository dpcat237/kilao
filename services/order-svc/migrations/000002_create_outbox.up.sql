CREATE TABLE outbox (
    id         text PRIMARY KEY,
    subject    text NOT NULL,
    headers    bytea NOT NULL,
    payload    bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    sent_at    timestamptz
);

CREATE INDEX outbox_unsent_created_at_idx ON outbox (created_at) WHERE sent_at IS NULL;
