package api

import (
	"slices"
	"testing"
	"time"

	"github.com/open-feature/go-sdk/openfeature"
	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/killswitch/flagdprovider"
	"github.com/tmorais/software-factory/internal/killswitch/flagdtest"
	"github.com/tmorais/software-factory/internal/workorder"
)

// spec: S225-7
func TestSystemAnswersWhileFlagdHangs(t *testing.T) {
	f := flagdtest.New(t)
	p, err := flagdprovider.New("127.0.0.1", f.Port())
	require.NoError(t, err)
	require.NoError(t, openfeature.SetNamedProviderAndWait(t.Name(), p))
	t.Cleanup(p.Shutdown)
	s := &Server{Kill: killswitch.NewOpenFeatureChecker(openfeature.NewClient(t.Name()))}

	sys, _ := systemBody(t, s)
	require.False(t, sys.SelfHostingKill.Killed)
	for _, k := range sys.KillSwitch {
		require.False(t, k.Killed, k.WorkClass)
	}

	f.Hang()
	start := time.Now()
	sys, body := systemBody(t, s)
	require.Less(t, time.Since(start), 4*time.Second)

	require.Equal(t, SelfHostingKill{Killed: true, Error: "flag unreadable"}, sys.SelfHostingKill)
	require.Len(t, sys.KillSwitch, len(workorder.MaxAutonomy))
	classes := []workorder.WorkClass{}
	for _, k := range sys.KillSwitch {
		classes = append(classes, k.WorkClass)
		require.True(t, k.Killed, k.WorkClass)
		require.Equal(t, "flag unreadable", k.Error, k.WorkClass)
	}
	require.True(t, slices.IsSorted(classes), classes)
	require.Contains(t, sys.Components, Component{Name: "flagd", Detail: "flag evaluation failed (fail-closed: treated as killed)"})
	require.NotContains(t, body, "deadline")
	require.NotContains(t, body, "127.0.0.1:")
}
