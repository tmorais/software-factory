package slug

import "testing"

func TestHiddenMakeMax(t *testing.T) {
	for _, c := range []struct {
		max  int
		want string
	}{{0, "ab-cd"}, {-1, "ab-cd"}, {99, "ab-cd"}, {5, "ab-cd"}, {4, "ab-c"}, {3, "ab"}, {1, "a"}} {
		if got := MakeMax("Ab cd", c.max); got != c.want {
			t.Errorf("max %d: got %q", c.max, got)
		}
	}
}
