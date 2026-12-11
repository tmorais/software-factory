-- Audit sink (local-profile step 8, P09). One global, append-only, hash-chained log.
--   event     canonical AuditEvent JSON, stored as text (jsonb would rewrite the hashed bytes)
--   event_id  hex(sha256(event)): dedupe key, because EmitAudit is retried without limit
--   prev_hash hash of row seq-1 (64 zeros for seq 1)
--   hash      hex(sha256(prev_hash || event)), both as UTF-8 text
-- Recompute in psql: encode(sha256(convert_to(prev_hash || event, 'UTF8')), 'hex')
CREATE TABLE audit_events (
    seq           bigint PRIMARY KEY CHECK (seq > 0),
    event_id      text NOT NULL UNIQUE,
    event         text NOT NULL,
    prev_hash     text NOT NULL,
    hash          text NOT NULL,
    work_order_id text GENERATED ALWAYS AS ((event::jsonb) ->> 'work_order_id') STORED,
    type          text GENERATED ALWAYS AS ((event::jsonb) ->> 'type') STORED,
    sha           text GENERATED ALWAYS AS ((event::jsonb) ->> 'sha') STORED,
    ingested_at   timestamptz NOT NULL DEFAULT now() -- database clock, informational, not hashed
);
CREATE INDEX audit_events_work_order ON audit_events (work_order_id, seq);

-- Append-only in the database, not only in code. The owner can still DISABLE
-- TRIGGER or DROP TABLE; Verify catches edits made that way.
CREATE FUNCTION audit_events_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'audit_events is append-only: % refused', TG_OP USING ERRCODE = 'insufficient_privilege';
END
$$;
CREATE TRIGGER audit_events_no_update_delete BEFORE UPDATE OR DELETE ON audit_events
    FOR EACH ROW EXECUTE FUNCTION audit_events_append_only();
CREATE TRIGGER audit_events_no_truncate BEFORE TRUNCATE ON audit_events
    FOR EACH STATEMENT EXECUTE FUNCTION audit_events_append_only();
-- ALWAYS: fire under session_replication_role = replica too.
ALTER TABLE audit_events ENABLE ALWAYS TRIGGER audit_events_no_update_delete;
ALTER TABLE audit_events ENABLE ALWAYS TRIGGER audit_events_no_truncate;
