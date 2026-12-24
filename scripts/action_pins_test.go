package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCheckActionPins(t *testing.T) {
	const sha = "0123456789012345678901234567890123456789"
	tests := []struct {
		name, file, line string
		ok               bool
	}{
		{"pinned step", "a.yml", "      - uses: actions/checkout@" + sha + " # v4.4.0", true},
		{"pinned key", "a.yaml", "        uses: org/repo/path@" + sha + "  # v1.2.3", true},
		{"local action", "a.yml", "      - uses: ./.github/actions/x", true},
		{"commented out", "a.yml", "      # - uses: actions/checkout@v4", true},
		{"major tag", "a.yml", "      - uses: actions/checkout@v4", false},
		{"branch", "a.yaml", "        uses: actions/checkout@main", false},
		{"short sha", "a.yml", "      - uses: actions/checkout@0123456 # v4.4.0", false},
		{"no version comment", "a.yml", "      - uses: actions/checkout@" + sha, false},
		{"quoted", "a.yml", `      - uses: "actions/checkout@v4"`, false},
		{"flow mapping", "a.yml", "      - {uses: actions/checkout@v4}", false},
		{"quoted key", "a.yml", `      - "uses": actions/checkout@v4`, false},
		{"image tag", "a.yml", "      - uses: docker://alpine:3", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, tt.file), []byte("steps:\n"+tt.line+"\n"), 0o600))
			out, err := exec.Command("bash", "check-action-pins.sh", dir).CombinedOutput()
			if tt.ok {
				require.NoError(t, err, string(out))
				return
			}
			require.Error(t, err)
			require.Contains(t, string(out), tt.file+":2:")
		})
	}

	t.Run("no workflow files", func(t *testing.T) {
		out, err := exec.Command("bash", "check-action-pins.sh", t.TempDir()).CombinedOutput()
		require.Error(t, err, string(out))
	})
}
