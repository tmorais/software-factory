// Package ledger keeps integer-cent account balances in memory.
//
// Every change to a balance is recorded as an Entry. Entries are never removed: a mistake is
// corrected by voiding the entry, which keeps the history readable for an audit.
//
// Amounts are whole cents in an int64, so no rounding happens anywhere in the package.
package ledger

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// MaxAmount is the largest amount, in cents, that one entry may move.
const MaxAmount int64 = 1_000_000_000_00

// MaxMemo is the longest memo, in bytes, that an entry may carry.
const MaxMemo = 140

// Errors returned by the ledger. Callers match them with errors.Is.
var (
	ErrUnknownAccount = errors.New("unknown account")
	ErrAccountExists  = errors.New("account already exists")
	ErrAccountClosed  = errors.New("account is closed")
	ErrBadAmount      = errors.New("amount must be positive and at most MaxAmount")
	ErrBadMemo        = errors.New("memo is too long or has control characters")
	ErrInsufficient   = errors.New("insufficient funds")
	ErrUnknownEntry   = errors.New("unknown entry")
	ErrAlreadyVoided  = errors.New("entry is already voided")
	ErrBadName        = errors.New("account name must be 1 to 64 of a-z, 0-9, dash or underscore")
)

// Kind says which way an entry moves money.
type Kind int

// The entry kinds.
const (
	Credit Kind = iota + 1
	Debit
)

// String returns the lower-case name of the kind.
func (k Kind) String() string {
	switch k {
	case Credit:
		return "credit"
	case Debit:
		return "debit"
	default:
		return "unknown"
	}
}

// Entry is one recorded change to an account.
type Entry struct {
	ID      int
	Account string
	Kind    Kind
	Cents   int64
	Memo    string
	At      time.Time
	Voided  bool
}

// signed is the effect of the entry on the balance.
func (e Entry) signed() int64 {
	if e.Kind == Debit {
		return -e.Cents
	}
	return e.Cents
}

// Account describes one account.
type Account struct {
	Name    string
	Opened  time.Time
	Closed  bool
	balance int64
}

// Ledger is safe for concurrent use.
type Ledger struct {
	mu       sync.Mutex
	now      func() time.Time
	accounts map[string]*Account
	entries  []Entry
}

// New returns an empty ledger. A nil clock means time.Now.
func New(clock func() time.Time) *Ledger {
	if clock == nil {
		clock = time.Now
	}
	return &Ledger{now: clock, accounts: map[string]*Account{}}
}

func validName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_'
		if !ok {
			return false
		}
	}
	return true
}

// Open creates an account with a zero balance.
func (l *Ledger) Open(name string) error {
	if !validName(name) {
		return fmt.Errorf("open %q: %w", name, ErrBadName)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.accounts[name]; ok {
		return fmt.Errorf("open %q: %w", name, ErrAccountExists)
	}
	l.accounts[name] = &Account{Name: name, Opened: l.now()}
	return nil
}

// Close marks an account closed. Only an account with a zero balance can be closed.
func (l *Ledger) Close(name string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.accounts[name]
	if !ok {
		return fmt.Errorf("close %q: %w", name, ErrUnknownAccount)
	}
	if a.Closed {
		return fmt.Errorf("close %q: %w", name, ErrAccountClosed)
	}
	if a.balance != 0 {
		return fmt.Errorf("close %q: balance is %s", name, FormatCents(a.balance))
	}
	a.Closed = true
	return nil
}

// Deposit adds cents to an account and returns the entry ID.
func (l *Ledger) Deposit(name string, cents int64, memo string) (int, error) {
	if cents <= 0 || cents > MaxAmount {
		return 0, fmt.Errorf("deposit to %q: %w", name, ErrBadAmount)
	}
	if len(memo) > MaxMemo || strings.ContainsAny(memo, "\n\r\t") {
		return 0, fmt.Errorf("deposit to %q: %w", name, ErrBadMemo)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.accounts[name]
	if !ok {
		return 0, fmt.Errorf("deposit to %q: %w", name, ErrUnknownAccount)
	}
	if a.Closed {
		return 0, fmt.Errorf("deposit to %q: %w", name, ErrAccountClosed)
	}
	return l.record(a, Credit, cents, memo), nil
}

// Withdraw removes cents from an account and returns the entry ID. Balances never go negative.
func (l *Ledger) Withdraw(name string, cents int64, memo string) (int, error) {
	if cents <= 0 || cents > MaxAmount {
		return 0, fmt.Errorf("withdraw from %q: %w", name, ErrBadAmount)
	}
	if len(memo) > MaxMemo || strings.ContainsAny(memo, "\n\r\t") {
		return 0, fmt.Errorf("withdraw from %q: %w", name, ErrBadMemo)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.accounts[name]
	if !ok {
		return 0, fmt.Errorf("withdraw from %q: %w", name, ErrUnknownAccount)
	}
	if a.Closed {
		return 0, fmt.Errorf("withdraw from %q: %w", name, ErrAccountClosed)
	}
	if a.balance < cents {
		return 0, fmt.Errorf("withdraw %s from %q: %w", FormatCents(cents), name, ErrInsufficient)
	}
	return l.record(a, Debit, cents, memo), nil
}

// record appends an entry and applies it. The caller holds l.mu.
func (l *Ledger) record(a *Account, kind Kind, cents int64, memo string) int {
	e := Entry{ID: len(l.entries) + 1, Account: a.Name, Kind: kind, Cents: cents, Memo: memo, At: l.now()}
	l.entries = append(l.entries, e)
	a.balance += e.signed()
	return e.ID
}

// Void reverses an entry. It fails when reversing would make the balance negative.
func (l *Ledger) Void(id int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if id < 1 || id > len(l.entries) {
		return fmt.Errorf("void %d: %w", id, ErrUnknownEntry)
	}
	e := &l.entries[id-1]
	if e.Voided {
		return fmt.Errorf("void %d: %w", id, ErrAlreadyVoided)
	}
	a := l.accounts[e.Account]
	if a.Closed {
		return fmt.Errorf("void %d: %w", id, ErrAccountClosed)
	}
	if a.balance-e.signed() < 0 {
		return fmt.Errorf("void %d: %w", id, ErrInsufficient)
	}
	a.balance -= e.signed()
	e.Voided = true
	return nil
}

// Balance returns the current balance in cents.
func (l *Ledger) Balance(name string) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.accounts[name]
	if !ok {
		return 0, fmt.Errorf("balance of %q: %w", name, ErrUnknownAccount)
	}
	return a.balance, nil
}

// Accounts returns a copy of every account, sorted by name.
func (l *Ledger) Accounts() []Account {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Account, 0, len(l.accounts))
	for _, a := range l.accounts {
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// History returns the entries of one account, oldest first, voided ones included.
func (l *Ledger) History(name string) ([]Entry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.accounts[name]; !ok {
		return nil, fmt.Errorf("history of %q: %w", name, ErrUnknownAccount)
	}
	var out []Entry
	for _, e := range l.entries {
		if e.Account == name {
			out = append(out, e)
		}
	}
	return out, nil
}

// Summary holds the totals of one account over a period.
type Summary struct {
	Account string
	Credits int64
	Debits  int64
	Count   int
}

// Net is the change of the balance over the period.
func (s Summary) Net() int64 { return s.Credits - s.Debits }

// Summarize totals the entries of an account with from <= At < to.
func (l *Ledger) Summarize(name string, from, to time.Time) (Summary, error) {
	history, err := l.History(name)
	if err != nil {
		return Summary{}, err
	}
	s := Summary{Account: name}
	for _, e := range history {
		if e.At.Before(from) || e.At.After(to) {
			continue
		}
		if e.Voided {
			continue
		}
		s.Count++
		switch e.Kind {
		case Credit:
			s.Credits += e.Cents
		case Debit:
			s.Debits += e.Cents
		}
	}
	return s, nil
}

// Statement renders the history of an account as plain text, one line per entry, followed by
// the balance. Voided entries are shown and marked, and do not count toward the balance.
func (l *Ledger) Statement(name string) (string, error) {
	history, err := l.History(name)
	if err != nil {
		return "", err
	}
	balance, err := l.Balance(name)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Statement for %s\n", name)
	for _, e := range history {
		mark := ""
		if e.Voided {
			mark = " (voided)"
		}
		fmt.Fprintf(&b, "%4d  %s  %-6s  %12s  %s%s\n",
			e.ID, e.At.UTC().Format("2006-01-02"), e.Kind, FormatCents(e.signed()), e.Memo, mark)
	}
	fmt.Fprintf(&b, "Balance: %s\n", FormatCents(balance))
	return b.String(), nil
}

// FormatCents renders cents as a decimal amount, for example -5 becomes "-0.05".
func FormatCents(cents int64) string {
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}

// ParseCents reads an amount written by FormatCents. It accepts an optional sign and requires
// exactly two decimals, so "12.5" and "12" are refused rather than guessed at.
func ParseCents(text string) (int64, error) {
	s := strings.TrimSpace(text)
	sign := int64(1)
	if strings.HasPrefix(s, "-") {
		sign, s = -1, s[1:]
	}
	whole, frac, ok := strings.Cut(s, ".")
	if !ok || whole == "" || len(frac) != 2 {
		return 0, fmt.Errorf("parse %q: %w", text, ErrBadAmount)
	}
	var total int64
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("parse %q: %w", text, ErrBadAmount)
		}
		total = total*10 + int64(r-'0')
		if total > MaxAmount {
			return 0, fmt.Errorf("parse %q: %w", text, ErrBadAmount)
		}
	}
	return sign * total, nil
}

// ExportCSV renders every entry of the ledger, oldest first, with a header line. Memos are quoted
// so that a comma or a quote in a memo does not shift the columns.
func (l *Ledger) ExportCSV() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var b strings.Builder
	b.WriteString("id,account,kind,amount,memo,date,voided\n")
	for _, e := range l.entries {
		memo := `"` + strings.ReplaceAll(e.Memo, `"`, `""`) + `"`
		fmt.Fprintf(&b, "%d,%s,%s,%s,%s,%s,%t\n",
			e.ID, e.Account, e.Kind, FormatCents(e.Cents), memo, e.At.UTC().Format(time.RFC3339), e.Voided)
	}
	return b.String()
}

// Total returns the sum of all balances, which equals the net of all entries that are not voided.
func (l *Ledger) Total() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	var total int64
	for _, a := range l.accounts {
		total += a.balance
	}
	return total
}
