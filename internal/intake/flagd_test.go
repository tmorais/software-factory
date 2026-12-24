//go:build intake

package intake_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/open-feature/go-sdk/openfeature"
	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/intake"
	"github.com/tmorais/software-factory/internal/intake/intaketest"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/killswitch/flagdprovider"
)

// spec: S278-9. A real flagd serves a copy of the committed flag file: turning factory-kill-intake on
// holds an approved candidate, and turning it off publishes it once.
func TestKillFlagWithFlagd(t *testing.T) {
	docker := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("docker", args...).Output()
		require.NoError(t, err, "docker %v", args)
		return strings.TrimSpace(string(out))
	}
	compose, err := os.ReadFile("../../deploy/local/docker-compose.yml")
	require.NoError(t, err)
	image := regexp.MustCompile(`ghcr\.io/open-feature/flagd:\S+`).FindString(string(compose))
	require.NotEmpty(t, image)
	committed, err := os.ReadFile("../../deploy/flags/factory-flags.flagd.json")
	require.NoError(t, err)
	off := regexp.MustCompile(`("factory-kill-intake"[^}]*\}[^}]*"defaultVariant": )"off"`)
	require.Regexp(t, off, string(committed), "the committed flag exists and is off")

	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o755))
	flags := filepath.Join(dir, "flags.json")
	set := func(variant string) {
		body := off.ReplaceAll(committed, []byte(`${1}"`+variant+`"`))
		require.True(t, bytes.Contains(body, []byte("factory-kill-intake")))
		require.NoError(t, os.WriteFile(flags, body, 0o644))
	}
	set("on")

	suffix := make([]byte, 6)
	_, err = rand.Read(suffix)
	require.NoError(t, err)
	name := "intake-flagd-" + hex.EncodeToString(suffix)
	docker("run", "-d", "--name", name, "-p", "127.0.0.1::8013", "-v", dir+":/flags:ro", image,
		"start", "--uri", "file:/flags/flags.json")
	t.Cleanup(func() { docker("rm", "-f", name) })
	address := docker("port", name, "8013/tcp")
	port, err := strconv.Atoi(address[strings.LastIndex(address, ":")+1:])
	require.NoError(t, err)

	require.Eventually(t, func() bool { // the provider gives up after 500 ms while flagd starts
		provider, err := flagdprovider.New("127.0.0.1", uint16(port))
		require.NoError(t, err)
		return openfeature.SetNamedProviderAndWait(name, provider) == nil
	}, 30*time.Second, 200*time.Millisecond, "flagd answers")
	checker := killswitch.NewOpenFeatureChecker(openfeature.NewClient(name))
	ctx := context.Background()
	require.Eventually(t, func() bool {
		killed, reason, err := checker.Killed(ctx, intake.KillClass)
		return killed && err == nil && strings.Contains(reason, "factory-kill-intake")
	}, 30*time.Second, 200*time.Millisecond, "flagd serves the flag")

	gh := &fakeGitHub{}
	e := intaketest.NewEnv(intake.NewMemory(), gh.client(t))
	e.Kill = checker
	id := approved(t, e)
	require.NoError(t, e.Tick(ctx))
	_, posts := gh.snapshot()
	require.Zero(t, posts)
	requireState(t, e, id, intake.StateApproved, 0)

	set("off")
	require.Eventually(t, func() bool {
		require.NoError(t, e.Tick(ctx))
		c, _ := e.Candidate(t, id)
		return c.State == intake.StatePromoted
	}, 30*time.Second, 200*time.Millisecond)
	_, posts = gh.snapshot()
	require.Equal(t, 1, posts)
}
