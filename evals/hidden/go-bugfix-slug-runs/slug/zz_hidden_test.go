package slug

import "testing"

func TestHiddenRuns(t *testing.T) {
	for in, want := range map[string]string{"Go -- fast!": "go-fast", "  a  b  ": "a-b", "***": "", "a.b": "a-b"} {
		if got := Make(in); got != want {
			t.Errorf("%q: got %q", in, got)
		}
	}
}
