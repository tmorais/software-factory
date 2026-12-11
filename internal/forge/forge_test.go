package forge

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRedactToken(t *testing.T) {
	require.Equal(t, "fatal: *** bad", Redact("fatal: test-token-123 bad", "test-token-123"))
}

func TestSummarize(t *testing.T) {
	done, failed := Summarize([]CheckRun{
		{Name: "lint", Status: "completed", Conclusion: "success"},
		{Name: "docs", Status: "completed", Conclusion: "skipped"},
		{Name: "unit", Status: "completed", Conclusion: "failure"},
		{Name: "e2e", Status: "in_progress"},
	})
	require.False(t, done)
	require.Equal(t, []string{"gh:unit"}, failed)
	done, failed = Summarize(nil)
	require.True(t, done)
	require.Empty(t, failed)
}
