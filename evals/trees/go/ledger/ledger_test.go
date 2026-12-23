package ledger

import "testing"

func TestDepositWithdraw(t *testing.T) {
	l := New(nil)
	if err := l.Open("alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Deposit("alice", 500, "pay"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Withdraw("alice", 200, "rent"); err != nil {
		t.Fatal(err)
	}
	if got, _ := l.Balance("alice"); got != 300 {
		t.Fatalf("balance %d", got)
	}
}
