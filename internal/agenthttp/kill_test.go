package agenthttp

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/open-feature/go-sdk/openfeature"
	"github.com/open-feature/go-sdk/openfeature/memprovider"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
)

// agentThen makes the fake agent change the pin, run during() while still "working", and report cost.
func (f *fixture) agentThen(version string, during func()) {
	f.agent = func(w http.ResponseWriter, p map[string]any) {
		require.NoError(f.t, os.WriteFile(filepath.Join(p["workspace"].(string), "requirements.txt"), []byte("requests=="+version+"\n"), 0o644))
		during()
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed", "cost_usd": 2.0})
	}
}

func (f *fixture) hasBranch(name string) bool {
	return exec.Command("git", "--git-dir="+f.remote, "rev-parse", "--verify", "--quiet", "refs/heads/"+name).Run() == nil
}

func requireKilled(t *testing.T, err error, flag string) {
	t.Helper()
	require.Equal(t, "KillSwitch", nonRetryableType(err), "%v", err)
	require.ErrorContains(t, err, flag)
	var ae *temporal.ApplicationError
	require.ErrorAs(t, err, &ae)
	var c playbook.AttemptCost
	require.NoError(t, ae.Details(&c))
	require.Equal(t, playbook.AttemptCost{CostUSD: 2, Known: true}, c, "the spend is still charged")
}

// spec: S248-1
// spec: S248-4
// spec: S248-5
func TestKillDuringAgentRunStopsPushAndPR(t *testing.T) {
	for _, tc := range []struct {
		name, flag string
		shadow     bool
		turnOn     func(*killswitch.Static)
	}{
		{"global", killswitch.GlobalFlag, false, func(k *killswitch.Static) { k.Global = true }},
		{"class", "factory-kill-dependency-upgrade", false, func(k *killswitch.Static) { k.Classes = map[string]bool{"dependency-upgrade": true} }},
		{"self-hosting", killswitch.SelfHostingFlag, false, func(k *killswitch.Static) { k.SelfHosting = true }},
		{"shadow push", killswitch.GlobalFlag, true, func(k *killswitch.Static) { k.Global = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			// The configured self repo is the target (FACTORY_SELF_REPO).
			kill := &killswitch.Static{SelfRepo: wo().Target.Repo}
			f.runner.Kill = kill
			f.agentThen("2.32.3", func() { tc.turnOn(kill) })
			_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo(), Shadow: tc.shadow})
			requireKilled(t, err, tc.flag)
			require.False(t, f.hasBranch("factory/wo-test-1"))
			require.False(t, f.hasBranch("shadow/wo-test-1"))
			require.Empty(t, f.ghCalls)
		})
	}
}

// killOncePushed turns the global flag on as soon as the branch is on the remote.
type killOncePushed struct {
	killswitch.Static
	f *fixture
}

func (k killOncePushed) Killed(ctx context.Context, class string) (bool, string, error) {
	k.Global = k.f.hasBranch("factory/wo-test-1")
	return k.Static.Killed(ctx, class)
}

// spec: S248-2
func TestKillBetweenPushAndPROpensNoPR(t *testing.T) {
	f := newFixture(t)
	f.runner.Kill = killOncePushed{f: f}
	f.agentThen("2.32.3", func() {})
	_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo()})
	requireKilled(t, err, killswitch.GlobalFlag)
	require.True(t, f.hasBranch("factory/wo-test-1"), "the pushed branch stays")
	require.Empty(t, f.ghCalls)
}

// spec: S248-3
func TestKillDuringAutoFixStopsPush(t *testing.T) {
	f := newFixture(t)
	first, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo()})
	require.NoError(t, err)
	kill := &killswitch.Static{}
	f.runner.Kill = kill
	f.agentThen("2.32.4", func() { kill.Global = true })
	_, err = f.runner.AutoFix(context.Background(), playbook.AutoFixRequest{
		WorkOrder: wo(), Agent: first, Attempt: 1,
		Checks: playbook.ChecksResult{HeadSHA: first.HeadSHA, Failures: []string{"unit"}},
	})
	requireKilled(t, err, killswitch.GlobalFlag)
	require.Equal(t, first.HeadSHA, remoteHead(t, f, first.Branch))
}

// spec: S248-4
func TestUnreadableOrMissingKillSwitchStopsPush(t *testing.T) {
	provider := memprovider.NewInMemoryProvider(map[string]memprovider.InMemoryFlag{})
	require.NoError(t, openfeature.SetNamedProviderAndWait(t.Name(), provider))
	for name, tc := range map[string]struct {
		kill KillSwitch
		want string
	}{
		"unreadable flag": {killswitch.NewOpenFeatureChecker(openfeature.NewClient(t.Name())), killswitch.GlobalFlag + " unreadable (fail-closed)"},
		"no checker":      {nil, "missing kill switch"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.runner.Kill = tc.kill
			f.agentThen("2.32.3", func() {})
			_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo()})
			requireKilled(t, err, tc.want)
			require.False(t, f.hasBranch("factory/wo-test-1"))
			require.Empty(t, f.ghCalls)
		})
	}
}

// spec: S248-5
func TestSelfHostingFlagLeavesOtherReposAlone(t *testing.T) {
	f := newFixture(t)
	f.runner.Kill = killswitch.Static{SelfHosting: true} // governs the default self repo only
	res, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo()})
	require.NoError(t, err)
	require.Equal(t, 7, res.PRNumber)
}

// spec: S292-6
// spec: S292-7
func TestRateLimitedPullRequest(t *testing.T) {
	setup := func(t *testing.T, during func(f *fixture)) (*fixture, context.Context) {
		f := newFixture(t)
		f.limitPosts = 1
		f.runner.Wait = func(context.Context, time.Duration) error { during(f); return nil }
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		t.Cleanup(cancel)
		return f, ctx
	}
	t.Run("waited out without running the agent again", func(t *testing.T) {
		f, ctx := setup(t, func(*fixture) {})
		res, err := f.runner.Run(ctx, playbook.AgentRequest{WorkOrder: wo()})
		require.NoError(t, err)
		require.Equal(t, 7, res.PRNumber)
		require.Len(t, f.agentReq, 1)
		require.Equal(t, []int{7}, f.openPRs)
	})
	t.Run("kill switch turned on during the wait", func(t *testing.T) {
		kill := &killswitch.Static{}
		f, ctx := setup(t, func(*fixture) { kill.Global = true })
		f.runner.Kill = kill
		f.agentThen("2.32.3", func() {})
		_, err := f.runner.Run(ctx, playbook.AgentRequest{WorkOrder: wo()})
		requireKilled(t, err, killswitch.GlobalFlag)
		require.Empty(t, f.openPRs)
		require.Equal(t, []string{"GET /repos/acme/sandbox/pulls", "POST /repos/acme/sandbox/pulls"}, f.ghCalls)
	})
}
