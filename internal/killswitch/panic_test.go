package killswitch

import (
	"bytes"
	"context"
	"log/slog"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/open-feature/go-sdk/openfeature"
	"github.com/open-feature/go-sdk/openfeature/memprovider"
	"github.com/stretchr/testify/require"
)

const panicSecret = "secret-panic-value"

// panicProvider panics when asked for flag (any flag if empty), after release closes if set.
// Every other flag is off.
type panicProvider struct {
	*memprovider.InMemoryProvider
	flag    string
	release chan struct{}
}

func (p panicProvider) BooleanEvaluation(_ context.Context, flag string, _ bool, _ openfeature.FlattenedContext) openfeature.BoolResolutionDetail {
	if p.flag != "" && p.flag != flag {
		return openfeature.BoolResolutionDetail{Value: false}
	}
	if p.release != nil {
		<-p.release
	}
	panic(panicSecret)
}

func panicChecker(t *testing.T, flag string, release chan struct{}) *OpenFeatureChecker {
	t.Helper()
	require.NoError(t, openfeature.SetNamedProviderAndWait(t.Name(),
		panicProvider{InMemoryProvider: memprovider.NewInMemoryProvider(nil), flag: flag, release: release}))
	return NewOpenFeatureChecker(openfeature.NewClient(t.Name()))
}

// spec: S228-1
func TestProviderPanicFailsClosed(t *testing.T) {
	for name, tc := range map[string]struct {
		flag string
		self bool
	}{
		"global": {flag: GlobalFlag},
		"class":  {flag: ClassFlag(class)},
		"self":   {flag: SelfHostingFlag, self: true},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			c := panicChecker(t, tc.flag, nil)
			var (
				killed bool
				reason string
				err    error
			)
			if tc.self {
				killed, reason, err = c.KilledForRepo(context.Background(), DefaultSelfRepo)
			} else {
				killed, reason, err = c.Killed(context.Background(), class)
			}
			require.True(t, killed)
			require.Error(t, err)
			require.Equal(t, "flag "+tc.flag+" unreadable (fail-closed)", reason)
			require.NotContains(t, err.Error(), panicSecret)
			require.Contains(t, logs.String(), "flag="+tc.flag)
			require.NotContains(t, logs.String(), panicSecret)
		})
	}
}

// evaluating reports whether any read goroutine is still running or unwinding.
func evaluating() bool {
	buf := make([]byte, 1<<20)
	return strings.Contains(string(buf[:runtime.Stack(buf, true)]), "panicProvider.BooleanEvaluation")
}

// spec: S228-2
func TestProviderPanicAfterTimeLimitDoesNotEndProcess(t *testing.T) {
	release := make(chan struct{})
	c := panicChecker(t, "", release)
	requireUnreadable(t, c, context.Background())
	require.True(t, evaluating())
	close(release)
	// Waiting for the goroutines to end keeps an unrecovered panic inside this test.
	require.Eventually(t, func() bool { return !evaluating() }, 5*time.Second, 10*time.Millisecond)
}
