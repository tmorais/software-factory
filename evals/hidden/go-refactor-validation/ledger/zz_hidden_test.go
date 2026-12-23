package ledger

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestHiddenHelpers(t *testing.T) {
	if err := validateEntry(1, "ok"); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(validateEntry(0, ""), ErrBadAmount) || !errors.Is(validateEntry(MaxAmount+1, ""), ErrBadAmount) ||
		!errors.Is(validateEntry(1, "a\nb"), ErrBadMemo) || !errors.Is(validateEntry(1, strings.Repeat("x", MaxMemo+1)), ErrBadMemo) {
		t.Fatal("validateEntry")
	}
	l := New(nil)
	_ = l.Open("a")
	l.mu.Lock()
	_, unknown := l.openAccount("b")
	a, err := l.openAccount("a")
	l.mu.Unlock()
	if !errors.Is(unknown, ErrUnknownAccount) || err != nil || a.Name != "a" {
		t.Fatal(unknown, err)
	}
	_ = l.Close("a")
	if _, err := l.Deposit("a", 1, ""); !errors.Is(err, ErrAccountClosed) || !strings.HasPrefix(err.Error(), `deposit to "a": `) {
		t.Fatal(err)
	}
	if _, err := l.Withdraw("a", 0, ""); !errors.Is(err, ErrBadAmount) || !strings.HasPrefix(err.Error(), `withdraw from "a": `) {
		t.Fatal(err)
	}
}

func TestHiddenHelpersAreUsed(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "ledger.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || (fn.Name.Name != "Deposit" && fn.Name.Name != "Withdraw") {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				switch f := call.Fun.(type) {
				case *ast.Ident:
					used[fn.Name.Name+" "+f.Name] = true
				case *ast.SelectorExpr:
					used[fn.Name.Name+" "+f.Sel.Name] = true
				}
			}
			return true
		})
	}
	for _, want := range []string{"Deposit validateEntry", "Deposit openAccount", "Withdraw validateEntry", "Withdraw openAccount"} {
		if !used[want] {
			t.Errorf("missing call: %s", want)
		}
	}
}
