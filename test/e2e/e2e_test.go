// End-to-end smoke test: a real (in-process) Temporal server, the real worker
// registration, the Factory API over HTTP, flagd-style kill switch via
// OpenFeature's in-memory provider. Lives in its own module so the Temporal
// server dependency tree stays out of the main module.
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/open-feature/go-sdk/openfeature"
	"github.com/open-feature/go-sdk/openfeature/memprovider"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/server/temporaltest"

	"github.com/tmorais/software-factory/internal/api"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	"github.com/tmorais/software-factory/internal/workorder"
)

func flags(t *testing.T, killGlobal bool) openfeature.IClient {
	mk := func(k string, on bool) memprovider.InMemoryFlag {
		v := "off"
		if on {
			v = "on"
		}
		return memprovider.InMemoryFlag{Key: k, State: memprovider.Enabled, DefaultVariant: v, Variants: map[string]any{"on": true, "off": false}}
	}
	p := memprovider.NewInMemoryProvider(map[string]memprovider.InMemoryFlag{
		killswitch.GlobalFlag:                   mk(killswitch.GlobalFlag, killGlobal),
		killswitch.ClassFlag("dependency-upgrade"): mk(killswitch.ClassFlag("dependency-upgrade"), false),
		killswitch.ClassFlag("cve-patch"):          mk(killswitch.ClassFlag("cve-patch"), false),
	})
	require.NoError(t, openfeature.SetNamedProviderAndWait(t.Name(), p))
	return openfeature.NewClient(t.Name())
}

func TestEndToEnd(t *testing.T) {
	srv := temporaltest.NewServer(temporaltest.WithT(t))
	tc := srv.GetDefaultClient()
	store := workorder.NewMemoryStore()

	w := worker.New(tc, playbook.TaskQueue, worker.Options{})
	w.RegisterWorkflow(playbook.Workflow)
	w.RegisterActivity(&playbook.Activities{P: playbook.Ports{
		Kill: killswitch.NewOpenFeatureChecker(flags(t, false)), Agent: &fakes.Agent{CostUSD: 4.5},
		CI: &fakes.CI{FailFirst: 1}, Risk: fakes.Risk{Level: workorder.RiskLow},
		Lander: fakes.Lander{}, Audit: &fakes.Audit{}, Store: store,
	}})
	require.NoError(t, w.Start())
	defer w.Stop()

	h := (&api.Server{Store: store, Runner: api.TemporalRunner{Client: tc, Config: playbook.DefaultConfig()},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: time.Now}).Handler()
	ts := httptest.NewServer(h)
	defer ts.Close()

	body, err := os.ReadFile("../../examples/workorders/dependency-upgrade.json")
	require.NoError(t, err)
	resp, err := http.Post(ts.URL+"/v1/workorders", "application/json", bytes.NewReader(body))
	require.NoError(t, err)
	require.Equal(t, http.StatusAccepted, resp.StatusCode)
	resp.Body.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var st playbook.State
	require.NoError(t, tc.GetWorkflow(ctx, "wo-2026-000123", "").Get(ctx, &st))
	require.Equal(t, workorder.StatusLanded, st.Status)
	require.Equal(t, 1, st.AutoFixes)
	require.Equal(t, "policy", st.Approver)

	resp, err = http.Get(ts.URL + "/v1/workorders/wo-2026-000123")
	require.NoError(t, err)
	defer resp.Body.Close()
	var rec workorder.Record
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&rec))
	require.Equal(t, workorder.StatusLanded, rec.Status)

	// Factory Console read model (ADR-0015): store list joined with real Temporal visibility.
	resp, err = http.Get(ts.URL + "/v1/workorders")
	require.NoError(t, err)
	defer resp.Body.Close()
	var pg api.ListPage
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&pg))
	require.Len(t, pg.Items, 1)
	require.Equal(t, "wo-2026-000123", pg.Items[0].ID)
	require.Equal(t, workorder.StatusLanded, pg.Items[0].Status)
	if pg.TemporalVisibility == "ok" && pg.Items[0].Temporal != nil {
		require.Equal(t, "COMPLETED", pg.Items[0].Temporal.Status)
	}
	// spec: S44-1
	cresp, err := http.Get(ts.URL + "/console/workorders/wo-2026-000123")
	require.NoError(t, err)
	defer cresp.Body.Close()
	require.Equal(t, http.StatusNotFound, cresp.StatusCode)
	_ = client.Client(tc)
}
