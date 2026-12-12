package pgaudit_test

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/audit/pgaudit"
	"github.com/tmorais/software-factory/internal/playbook"
)

func event(typ string) playbook.AuditEvent {
	return playbook.AuditEvent{
		WorkOrderID: "wo-1", Type: typ, SHA: "abc123",
		At:    time.Date(2026, 12, 11, 10, 0, 0, 123456789, time.UTC),
		Attrs: map[string]string{"b": "2", "a": "1"},
	}
}

func TestCanonicalIsStable(t *testing.T) {
	utc := event("checks.passed")
	offset := utc
	offset.At = utc.At.In(time.FixedZone("BRT", -3*3600)) // same instant, as a Temporal round trip may return it

	a, err := pgaudit.Canonical(utc)
	require.NoError(t, err)
	b, err := pgaudit.Canonical(offset)
	require.NoError(t, err)
	require.Equal(t, string(a), string(b))
	require.Equal(t, `{"work_order_id":"wo-1","type":"checks.passed","sha":"abc123","at":"2026-12-11T10:00:00.123456789Z","attrs":{"a":"1","b":"2"}}`, string(a))
	require.Equal(t, pgaudit.EventID(a), pgaudit.EventID(b))
}

func TestLinkHashDefinition(t *testing.T) {
	doc := []byte(`{"x":1}`)
	sum := sha256.Sum256(append([]byte(pgaudit.GenesisHash), doc...))
	require.Equal(t, hex.EncodeToString(sum[:]), pgaudit.LinkHash(pgaudit.GenesisHash, doc))
	require.Len(t, pgaudit.GenesisHash, 64)
}

// chain builds n valid rows in memory.
func chain(t *testing.T, n int) []pgaudit.Row {
	t.Helper()
	rows := make([]pgaudit.Row, 0, n)
	prev := pgaudit.GenesisHash
	for i := range n {
		ev := event("e")
		ev.Attrs = map[string]string{"i": string(rune('a' + i))}
		doc, err := pgaudit.Canonical(ev)
		require.NoError(t, err)
		r := pgaudit.Row{Seq: int64(i + 1), EventID: pgaudit.EventID(doc), Event: string(doc), PrevHash: prev, Hash: pgaudit.LinkHash(prev, doc)}
		rows = append(rows, r)
		prev = r.Hash
	}
	return rows
}

// firstBreak mirrors Verify's walk over in-memory rows.
func firstBreak(rows []pgaudit.Row) (int64, string) {
	prevSeq, prevHash := int64(0), pgaudit.GenesisHash
	for _, r := range rows {
		if err := pgaudit.CheckLink(prevSeq, prevHash, r); err != nil {
			return r.Seq, err.Error()
		}
		prevSeq, prevHash = r.Seq, r.Hash
	}
	return 0, ""
}

func TestCheckLink(t *testing.T) {
	tests := []struct {
		name    string
		tamper  func([]pgaudit.Row) []pgaudit.Row
		wantSeq int64
		reason  string
	}{
		{"intact", func(r []pgaudit.Row) []pgaudit.Row { return r }, 0, ""},
		{"event edited", func(r []pgaudit.Row) []pgaudit.Row { r[2].Event = `{"forged":true}`; return r }, 3, "hash"},
		{"hash edited", func(r []pgaudit.Row) []pgaudit.Row { r[2].Hash = pgaudit.GenesisHash; return r }, 3, "does not match sha256(prev_hash || event)"},
		{"whole row rewritten", func(r []pgaudit.Row) []pgaudit.Row {
			doc := []byte(`{"forged":true}`)
			r[2].Event, r[2].EventID, r[2].Hash = string(doc), pgaudit.EventID(doc), pgaudit.LinkHash(r[2].PrevHash, doc)
			return r
		}, 4, "prev_hash"},
		{"event and hash rewritten", func(r []pgaudit.Row) []pgaudit.Row {
			r[2].Event = `{"forged":true}`
			r[2].Hash = pgaudit.LinkHash(r[2].PrevHash, []byte(r[2].Event))
			return r
		}, 3, "event_id"},
		{"middle row deleted", func(r []pgaudit.Row) []pgaudit.Row { return append(r[:2], r[3:]...) }, 4, "sequence gap"},
		{"first row deleted", func(r []pgaudit.Row) []pgaudit.Row { return r[1:] }, 2, "sequence gap"},
		{"rows swapped", func(r []pgaudit.Row) []pgaudit.Row {
			r[1].Seq, r[2].Seq = r[2].Seq, r[1].Seq
			r[1], r[2] = r[2], r[1]
			return r
		}, 2, "prev_hash"},
		{"forged row appended", func(r []pgaudit.Row) []pgaudit.Row {
			doc := `{"forged":true}`
			return append(r, pgaudit.Row{Seq: 6, EventID: pgaudit.EventID([]byte(doc)), Event: doc, PrevHash: pgaudit.GenesisHash, Hash: pgaudit.LinkHash(pgaudit.GenesisHash, []byte(doc))})
		}, 6, "prev_hash"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			seq, reason := firstBreak(tc.tamper(chain(t, 5)))
			require.Equal(t, tc.wantSeq, seq, reason)
			require.Contains(t, reason, tc.reason)
		})
	}
}
