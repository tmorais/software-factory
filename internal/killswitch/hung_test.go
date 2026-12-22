package killswitch

import (
	"context"
	"testing"
	"time"

	"github.com/open-feature/go-sdk/openfeature"
	"github.com/open-feature/go-sdk/openfeature/memprovider"
	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/killswitch/flagdprovider"
	"github.com/tmorais/software-factory/internal/killswitch/flagdtest"
)

const class = "bugfix"

// bound is the check limit plus scheduling slack.
const bound = checkTimeout + 500*time.Millisecond

// flagdChecker wires a checker to the fake flagd exactly as factoryd does.
func flagdChecker(t *testing.T, f *flagdtest.Server) (*OpenFeatureChecker, openfeature.IClient, error) {
	t.Helper()
	p, err := flagdprovider.New("127.0.0.1", f.Port())
	require.NoError(t, err)
	initErr := openfeature.SetNamedProviderAndWait(t.Name(), p)
	t.Cleanup(p.Shutdown)
	client := openfeature.NewClient(t.Name())
	return NewOpenFeatureChecker(client), client, initErr
}

func warmChecker(t *testing.T, f *flagdtest.Server) *OpenFeatureChecker {
	t.Helper()
	c, _, err := flagdChecker(t, f)
	require.NoError(t, err)
	requireAlive(t, c)
	return c
}

func requireAlive(t *testing.T, c *OpenFeatureChecker) {
	t.Helper()
	killed, reason, err := c.Killed(context.Background(), class)
	require.NoError(t, err)
	require.False(t, killed, reason)
	killed, reason, err = c.KilledForRepo(context.Background(), DefaultSelfRepo)
	require.NoError(t, err)
	require.False(t, killed, reason)
}

func requireUnreadable(t *testing.T, c *OpenFeatureChecker, ctx context.Context) {
	t.Helper()
	for name, check := range map[string]func() (bool, string, error){
		"class": func() (bool, string, error) { return c.Killed(ctx, class) },
		"self":  func() (bool, string, error) { return c.KilledForRepo(ctx, DefaultSelfRepo) },
	} {
		start := time.Now()
		killed, reason, err := check()
		require.Less(t, time.Since(start), bound, name)
		require.True(t, killed, name)
		require.Error(t, err, name)
		require.Contains(t, reason, "unreadable (fail-closed)", name)
	}
}

func recovers(t *testing.T, c *OpenFeatureChecker) {
	t.Helper()
	require.Eventually(t, func() bool {
		killed, _, err := c.Killed(context.Background(), class)
		return !killed && err == nil
	}, 10*time.Second, 50*time.Millisecond)
	requireAlive(t, c)
}

// spec: S225-1
// spec: S225-4
func TestHungFlagdAfterGoodReadFailsClosedAndRecovers(t *testing.T) {
	// The environment cannot bring back cached or in-memory values.
	t.Setenv("FLAGD_CACHE", "lru")
	t.Setenv("FLAGD_RESOLVER", "in-process")
	f := flagdtest.New(t)
	c := warmChecker(t, f)
	f.Hang()
	requireUnreadable(t, c, context.Background())
	f.Resume()
	recovers(t, c)
}

// The library's own deadline is raised, so only checkTimeout can bound the call.
// spec: S225-6
func TestCheckLimitBoundsHungFlagdWithoutLibraryDeadline(t *testing.T) {
	t.Setenv("FLAGD_DEADLINE_MS", "60000")
	f := flagdtest.New(t)
	c := warmChecker(t, f)
	f.Hang()
	requireUnreadable(t, c, context.Background())
}

// spec: S225-2
func TestFlagTurnedOnIsSeenByNextCheck(t *testing.T) {
	f := flagdtest.New(t)
	c := warmChecker(t, f)
	f.Set(SelfHostingFlag, true)
	killed, reason, err := c.KilledForRepo(context.Background(), DefaultSelfRepo)
	require.NoError(t, err)
	require.True(t, killed)
	require.Equal(t, "flag "+SelfHostingFlag+" is on", reason)

	// Turned on while flagd hangs: killed during the hang, and by the flag itself afterwards.
	f.Hang()
	f.Set(GlobalFlag, true)
	requireUnreadable(t, c, context.Background())
	f.Resume()
	require.Eventually(t, func() bool {
		killed, reason, err := c.Killed(context.Background(), class)
		return killed && err == nil && reason == "flag "+GlobalFlag+" is on"
	}, 10*time.Second, 50*time.Millisecond)
}

// spec: S225-3
// spec: S225-4
func TestStoppedFlagdFailsClosedAtOnceAndRecovers(t *testing.T) {
	f := flagdtest.New(t)
	c := warmChecker(t, f)
	f.Stop()
	requireUnreadable(t, c, context.Background())
	f.Start()
	recovers(t, c)
}

// spec: S225-5
func TestFlagdHungAtStartupFailsClosedAndRecovers(t *testing.T) {
	f := flagdtest.New(t)
	f.Hang()
	c, client, err := flagdChecker(t, f)
	require.Error(t, err)
	require.NotEqual(t, openfeature.ReadyState, client.State())
	// flagd v0.8.1 gives up on a hung Init without synchronising with it, so later reads race on the
	// client it built. Waiting for Init's request gives the race detector that ordering.
	require.Eventually(t, func() bool { return f.Held() > 0 }, 5*time.Second, 10*time.Millisecond)
	requireUnreadable(t, c, context.Background())
	f.Resume()
	recovers(t, c)
}

// deafProvider ignores the context. With block set it never answers until the channel closes.
type deafProvider struct {
	*memprovider.InMemoryProvider
	block chan struct{}
}

func (p deafProvider) BooleanEvaluation(context.Context, string, bool, openfeature.FlattenedContext) openfeature.BoolResolutionDetail {
	if p.block != nil {
		<-p.block
	}
	return openfeature.BoolResolutionDetail{Value: false}
}

func deafChecker(t *testing.T, block chan struct{}) *OpenFeatureChecker {
	t.Helper()
	require.NoError(t, openfeature.SetNamedProviderAndWait(t.Name(),
		deafProvider{InMemoryProvider: memprovider.NewInMemoryProvider(nil), block: block}))
	return NewOpenFeatureChecker(openfeature.NewClient(t.Name()))
}

// spec: S225-6
func TestCheckLimitBoundsProviderThatIgnoresContext(t *testing.T) {
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	c := deafChecker(t, block)
	requireUnreadable(t, c, context.Background())

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	start := time.Now()
	killed, _, err := c.Killed(ctx, class)
	require.Less(t, time.Since(start), checkTimeout)
	require.True(t, killed)
	require.ErrorIs(t, err, context.Canceled)
}

// The provider answers "off" at once, so only the context check can refuse the answer.
// spec: S225-6
func TestCancelledCallerIsNeverToldNotKilled(t *testing.T) {
	c := deafChecker(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 200 {
		killed, _, err := c.Killed(ctx, class)
		require.True(t, killed)
		require.ErrorIs(t, err, context.Canceled)
		killed, _, err = c.KilledForRepo(ctx, DefaultSelfRepo)
		require.True(t, killed)
		require.ErrorIs(t, err, context.Canceled)
	}
}

// endedContext reports cancellation but never closes Done, so read must take the provider's
// answer and can only refuse it by checking Err afterwards.
type endedContext struct{ context.Context }

func (endedContext) Done() <-chan struct{} { return nil }
func (endedContext) Err() error            { return context.Canceled }

// spec: S225-6
func TestAnswerToAnEndedContextIsRefused(t *testing.T) {
	killed, reason, err := deafChecker(t, nil).read(endedContext{context.Background()}, GlobalFlag)
	require.True(t, killed, reason)
	require.ErrorIs(t, err, context.Canceled)
}
