package playbook

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// spec: S67-2
func TestPublicReason(t *testing.T) {
	for input, want := range map[string]string{
		"landing failed: arbitrary response": "landing failed",
		"halted before land: flag factory-kill-global unreadable (fail-closed): raw provider error": "halted before land: flag factory-kill-global unreadable (fail-closed)",
		"rejected by reviewer: ghp_example":     "details redacted",
		"rejected by reviewer: missing\n tests": "rejected by reviewer: missing tests",
		strings.Repeat("例", 501):                strings.Repeat("例", 500) + "…",
	} {
		require.Equal(t, want, publicReason(input))
	}
}
