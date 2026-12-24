package archtest

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// spec: S230-10
func TestCIWorkflowRunRules(t *testing.T) {
	data, err := os.ReadFile("../../.github/workflows/ci.yml")
	require.NoError(t, err)
	var wf struct {
		On struct {
			Push struct {
				Branches []string `yaml:"branches"`
			} `yaml:"push"`
		} `yaml:"on"`
		Concurrency map[string]string `yaml:"concurrency"`
		Jobs        map[string]struct {
			If          string `yaml:"if"`
			Concurrency any    `yaml:"concurrency"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(data, &wf))

	require.Equal(t, []string{"main"}, wf.On.Push.Branches)
	require.Equal(t, map[string]string{
		// One group per pull request number; a push run has no number, so its run id gives it a group of its own.
		"group":              "ci-${{ github.event.pull_request.number || github.run_id }}",
		"cancel-in-progress": "${{ github.event_name == 'pull_request' }}",
	}, wf.Concurrency)
	require.Equal(t, "github.event_name == 'push'", wf.Jobs["agent-image"].If, "agent-image runs only on push")
	for name, job := range wf.Jobs {
		require.Nil(t, job.Concurrency, "job %s: the workflow-level rules are the only concurrency rules", name)
	}
}
