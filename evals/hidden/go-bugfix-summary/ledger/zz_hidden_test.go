package ledger

import (
	"testing"
	"time"
)

func TestHiddenSummaryBounds(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start
	l := New(func() time.Time { return now })
	_ = l.Open("a")
	_, _ = l.Deposit("a", 10, "")
	now = start.Add(time.Hour)
	_, _ = l.Deposit("a", 20, "")
	first, _ := l.Summarize("a", start, now)
	second, _ := l.Summarize("a", now, now.Add(time.Hour))
	if first.Credits != 10 || first.Count != 1 || second.Credits != 20 || second.Count != 1 {
		t.Fatalf("%+v %+v", first, second)
	}
}
