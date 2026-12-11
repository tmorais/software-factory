-- Work Order store (local-profile step 7, ADR-0016). Same shape as workorder.Record.
CREATE TABLE IF NOT EXISTS work_orders (
    id         text        PRIMARY KEY,
    work_order jsonb       NOT NULL,
    status     text        NOT NULL,
    run_id     text        NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL
);
