package forge

import "testing"

// spec: S87-3
func TestPatchContext(t *testing.T) {
	const patch = "@@ -3 +3 @@ unchanged function\n-old\n+@@ new  \n"
	if got := stripHeadings(patch); got != "@@ -3 +3 @@\n-old\n+@@ new  \n" {
		t.Fatalf("unexpected patch %q", got)
	}
}
