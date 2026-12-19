package playbook

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// spec: S67-2
func TestPublicReason(t *testing.T) {
	for input, want := range map[string]string{
		"halted before land: kill switch check failed: nested checks failed to run: secret": "halted before land: kill switch check failed",
		"halted before autofix-2: self-hosting kill check failed: raw landing failed: more": "halted before autofix-2: self-hosting kill check failed",
		"rejected by reviewer: missing basic tests":                                         "rejected by reviewer: missing basic tests",
		"postgresql+psycopg://dbuser:example@localhost/db":                                  "details redacted",
		"token\u2003=example":                        "details redacted",
		strings.Repeat("a", 501) + " Bearer example": "details redacted",
		"landing failed: arbitrary response":         "landing failed",
		"halted before land: flag factory-kill-global unreadable (fail-closed): raw provider error": "halted before land: flag factory-kill-global unreadable (fail-closed)",
		"rejected by reviewer: ghp_example":     "details redacted",
		"rejected by reviewer: missing\n tests": "rejected by reviewer: missing tests",
		strings.Repeat("例", 501):                strings.Repeat("例", 500) + "…",
	} {
		require.Equal(t, want, publicReason(input))
	}
}
