package ledger

import (
	"errors"
	"testing"
)

func TestHiddenTransfer(t *testing.T) {
	l := New(nil)
	for _, n := range []string{"a", "b", "c"} {
		if err := l.Open(n); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := l.Deposit("a", 100, ""); err != nil {
		t.Fatal(err)
	}
	if err := l.Close("c"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		from, to string
		cents    int64
		want     error
	}{
		{"a", "a", 10, ErrSameAccount}, {"a", "nobody", 10, ErrUnknownAccount}, {"a", "c", 10, ErrAccountClosed},
		{"a", "b", 101, ErrInsufficient}, {"a", "b", 0, ErrBadAmount},
	} {
		if _, _, err := l.Transfer(c.from, c.to, c.cents, ""); !errors.Is(err, c.want) {
			t.Errorf("%+v: got %v", c, err)
		}
	}
	if got, _ := l.Balance("a"); got != 100 {
		t.Fatalf("balance changed by a failed transfer: %d", got)
	}
	if h, _ := l.History("a"); len(h) != 1 {
		t.Fatalf("failed transfers recorded entries: %d", len(h))
	}
	d, c, err := l.Transfer("a", "b", 40, "rent")
	if err != nil || d == c {
		t.Fatal(d, c, err)
	}
	a, _ := l.Balance("a")
	b, _ := l.Balance("b")
	if a != 60 || b != 40 {
		t.Fatal(a, b)
	}
}
