-- One active Work Order for the factory's own repo (ADR-0025, #160). The partial unique index is
-- the only arbiter across API instances. The repo literal mirrors killswitch.DefaultSelfRepo and
-- the status list mirrors workorder.Status.Terminal. COLLATE "C" pins ASCII folding, so a Turkish
-- or other database locale cannot make TMORAIS escape the predicate while the API's EqualFold
-- treats it as self. Existing duplicates make this migration fail without touching rows; resolve
-- them by hand, then restart.
CREATE UNIQUE INDEX work_orders_self_active ON work_orders ((lower((work_order->'target'->>'repo') COLLATE "C")))
    WHERE lower((work_order->'target'->>'repo') COLLATE "C") = 'tmorais/software-factory'
      AND status NOT IN ('landed', 'halted', 'failed', 'rejected', 'shadow-completed');
