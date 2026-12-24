package scripts_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// ADR-0014: a job that runs containers or builds images first proves that AWS is unreachable from them.
func TestContainerJobsCheckAWSIsUnreachable(t *testing.T) {
	data, err := os.ReadFile("../.github/workflows/ci.yml")
	require.NoError(t, err)
	_, jobs, ok := strings.Cut(string(data), "\njobs:\n")
	require.True(t, ok)
	runsContainers := regexp.MustCompile(`make test-intake|make test-verify-agent-image|docker compose|docker buildx|docker run`)
	starts := regexp.MustCompile(`(?m)^  [a-z0-9-]+:\n`).FindAllStringIndex(jobs, -1)
	checked := 0
	for i, at := range starts {
		end := len(jobs)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		job := jobs[at[0]:end]
		if first := runsContainers.FindStringIndex(job); first != nil {
			checked++
			check := strings.Index(job, "scripts/ci-check-aws-containers.sh")
			require.True(t, check >= 0 && check < first[0], "job %s", strings.TrimSpace(jobs[at[0]:at[1]]))
		}
	}
	require.Positive(t, checked)
}
