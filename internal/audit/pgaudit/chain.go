package pgaudit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tmorais/software-factory/internal/playbook"
)

// GenesisHash is the prev_hash of the first row in the chain.
var GenesisHash = strings.Repeat("0", 64)

// Canonical returns the exact bytes that are stored and hashed for ev: the
// AuditEvent JSON (same schema as the aws sink) with At in UTC. encoding/json
// sorts map keys, so Attrs order does not matter. UTC matters because the event
// reaches the activity through Temporal's JSON payloads, which may hand back a
// fixed-offset location; without it a retry could hash differently.
func Canonical(ev playbook.AuditEvent) ([]byte, error) {
	ev.At = ev.At.UTC()
	b, err := json.Marshal(ev)
	if err != nil {
		return nil, fmt.Errorf("pgaudit: encode event: %w", err)
	}
	return b, nil
}

// EventID is hex(sha256(canonical event)): the idempotency key. A retried
// EmitAudit carries the same event, so it maps to the same row.
func EventID(canonical []byte) string {
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

// LinkHash is hex(sha256(prevHash || canonical)), prevHash as its hex text.
func LinkHash(prevHash string, canonical []byte) string {
	h := sha256.New()
	h.Write([]byte(prevHash))
	h.Write(canonical)
	return hex.EncodeToString(h.Sum(nil))
}

// Row is one stored audit_events row, as Verify reads it.
type Row struct {
	Seq      int64
	EventID  string
	Event    string
	PrevHash string
	Hash     string
}

// CheckLink reports why row does not follow a row with sequence prevSeq and
// hash prevHash (use 0 and GenesisHash for the first row), or nil.
func CheckLink(prevSeq int64, prevHash string, row Row) error {
	switch {
	case row.Seq != prevSeq+1:
		return fmt.Errorf("sequence gap: want seq %d, got %d (rows deleted or inserted)", prevSeq+1, row.Seq)
	case row.PrevHash != prevHash:
		return fmt.Errorf("prev_hash %s does not match hash of seq %d (%s)", short(row.PrevHash), prevSeq, short(prevHash))
	case row.Hash != LinkHash(row.PrevHash, []byte(row.Event)):
		return fmt.Errorf("hash %s does not match sha256(prev_hash || event): event or hash edited", short(row.Hash))
	case row.EventID != EventID([]byte(row.Event)):
		return fmt.Errorf("event_id %s does not match sha256(event)", short(row.EventID))
	}
	return nil
}

func short(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}
