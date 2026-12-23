//go:build intake

package aws_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	intakeaws "github.com/tmorais/software-factory/internal/intake/aws"
	"github.com/tmorais/software-factory/internal/intake/intaketest"
)

// spec: S278-20. The Compose service keeps its data when the container is removed and created again.
// The test overlay only adds a loopback port; the project name keeps it apart from other stacks.
func TestCandidateSurvivesContainerRecreation(t *testing.T) {
	random := func() string {
		b := make([]byte, 8)
		_, err := rand.Read(b)
		require.NoError(t, err)
		return hex.EncodeToString(b)
	}
	id, secret := "AKIA"+strings.ToUpper(random()), random()+random()
	overlay := filepath.Join(t.TempDir(), "publish.yml")
	require.NoError(t, os.WriteFile(overlay, []byte("services:\n  intake-db:\n    networks: [intake, default]\n    ports: [\"127.0.0.1::18080\"]\n"), 0o600))
	project := "intake-restart-" + random()
	compose := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("docker", append([]string{"compose", "-p", project, "-f", "../../../deploy/local/docker-compose.yml",
			"-f", overlay, "--profile", "intake"}, args...)...)
		cmd.Env = append(os.Environ(), "FACTORY_INTAKE_DB_KEY_ID="+id, "FACTORY_INTAKE_DB_SECRET="+secret)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		require.NoError(t, err, stderr.String())
		return strings.TrimSpace(string(out))
	}
	t.Cleanup(func() { compose("down", "-v") })

	start := func() intaketest.Env {
		t.Helper()
		compose("up", "-d", "--wait", "intake-db")
		s, err := intakeaws.New(intakeaws.Config{Endpoint: "http://" + compose("port", "intake-db", "18080"), KeyID: id, Secret: secret})
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		require.NoError(t, s.Ensure(ctx))
		return intaketest.NewEnv(s, nil)
	}
	first := start()
	cand := first.Record(t, intaketest.Signal("e1", "export"))
	before := compose("ps", "-q", "intake-db")

	compose("rm", "-sf", "intake-db")
	second := start()
	require.NotEqual(t, before, compose("ps", "-q", "intake-db"), "a new container")
	c, ev := second.Candidate(t, cand)
	require.Equal(t, 1, c.Signals)
	require.Len(t, ev, 1)
}
