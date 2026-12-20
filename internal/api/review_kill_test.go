package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/workorder"
)

// repoKill is a fake Checker + TargetChecker that records the repo it was asked about.
type repoKill struct {
	killswitch.Static
	killed  bool
	err     error
	gotRepo string
}

func (r *repoKill) KilledForRepo(_ context.Context, repo string) (bool, string, error) {
	r.gotRepo = repo
	return r.killed, "reason", r.err
}

// classOnlyKill implements Checker but not TargetChecker.
type classOnlyKill struct{}

func (classOnlyKill) Killed(context.Context, string) (bool, string, error) { return false, "", nil }

func systemBody(t *testing.T, s *Server) (System, string) {
	t.Helper()
	rec := get(s.Handler(), "/v1/system")
	require.Equal(t, http.StatusOK, rec.Code)
	var sys System
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &sys))
	return sys, rec.Body.String()
}

// spec: S112-3
// spec: S156-1
// spec: S156-2
func TestReviewKillState(t *testing.T) {
	provider := errors.New("flagd secret-host:8013 refused")
	for _, c := range []struct {
		name       string
		kill       killswitch.Checker
		selfRepo   string
		wantRepo   string
		wantKilled bool
		wantErr    string
	}{
		{"default repo off", &repoKill{}, "", killswitch.DefaultSelfRepo, false, ""},
		{"default repo on", &repoKill{killed: true}, "", killswitch.DefaultSelfRepo, true, ""},
		{"overridden repo off", &repoKill{}, "acme/self", "acme/self", false, ""},
		{"overridden repo on", &repoKill{killed: true}, "acme/self", "acme/self", true, ""},
		{"evaluation error", &repoKill{killed: true, err: provider}, "", killswitch.DefaultSelfRepo, true, "flag unreadable"},
		{"error with killed false still fails closed", &repoKill{err: provider}, "", killswitch.DefaultSelfRepo, true, "flag unreadable"},
		{"nil checker", nil, "", "", true, ""},
		{"checker without KilledForRepo", classOnlyKill{}, "", "", true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _, _ := consoleServer(t)
			s.Kill, s.SelfRepo = c.kill, c.selfRepo
			sys, body := systemBody(t, s)
			require.Equal(t, c.wantKilled, sys.SelfHostingKill.Killed)
			require.Equal(t, c.wantErr, sys.SelfHostingKill.Error)
			require.NotContains(t, body, "secret-host")
			if rk, ok := c.kill.(*repoKill); ok {
				require.Equal(t, c.wantRepo, rk.gotRepo)
			}
			require.Contains(t, body, `"self_hosting_kill"`)
		})
	}
}

// spec: S112-3
// spec: S156-1
func TestReviewKillStateKeepsClassRows(t *testing.T) {
	s, _, _ := consoleServer(t)
	s.Kill = &repoKill{Static: killswitch.Static{Classes: map[string]bool{"bugfix": true}}, killed: true}
	sys, _ := systemBody(t, s)
	require.Len(t, sys.KillSwitch, len(workorder.MaxAutonomy))
	for i, k := range sys.KillSwitch {
		require.Equal(t, k.WorkClass == workorder.ClassBugfix, k.Killed, k.WorkClass)
		if i > 0 {
			require.Less(t, string(sys.KillSwitch[i-1].WorkClass), string(k.WorkClass))
		}
	}
	require.True(t, sys.SelfHostingKill.Killed)
}
