-- Console list (local-profile step 14, ADR-0015): keyset paging newest first.
CREATE INDEX IF NOT EXISTS work_orders_updated ON work_orders (updated_at DESC, id DESC);
