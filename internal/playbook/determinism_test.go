package playbook

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Invariant 6 and ADR-0019: spans and metrics live in activities, never in the workflow function.
func TestWorkflowHasNoTelemetry(t *testing.T) {
	src, err := os.ReadFile("workflow.go")
	require.NoError(t, err)
	require.False(t, strings.Contains(string(src), "opentelemetry"), "workflow.go must not import OpenTelemetry")
}
