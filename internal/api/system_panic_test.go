package api

import (
	"context"
	"testing"

	"github.com/open-feature/go-sdk/openfeature"
	"github.com/open-feature/go-sdk/openfeature/memprovider"
	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/workorder"
)

type panicFlags struct{ *memprovider.InMemoryProvider }

func (panicFlags) BooleanEvaluation(context.Context, string, bool, openfeature.FlattenedContext) openfeature.BoolResolutionDetail {
	panic("secret-panic-value")
}

// spec: S228-3
func TestSystemSurvivesPanickingFlagProvider(t *testing.T) {
	require.NoError(t, openfeature.SetNamedProviderAndWait(t.Name(), panicFlags{memprovider.NewInMemoryProvider(nil)}))
	s := &Server{Kill: killswitch.NewOpenFeatureChecker(openfeature.NewClient(t.Name()))}

	sys, body := systemBody(t, s)

	require.Equal(t, SelfHostingKill{Killed: true, Error: "flag unreadable"}, sys.SelfHostingKill)
	require.Len(t, sys.KillSwitch, len(workorder.MaxAutonomy))
	for _, k := range sys.KillSwitch {
		require.True(t, k.Killed, k.WorkClass)
		require.Equal(t, "flag unreadable", k.Error, k.WorkClass)
	}
	require.NotContains(t, body, "secret-panic-value")
}
