//go:build compose

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/tmorais/software-factory/internal/api"
	"github.com/tmorais/software-factory/internal/audit/pgaudit"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	"github.com/tmorais/software-factory/internal/wocompile"
	"github.com/tmorais/software-factory/internal/workorder"
	"github.com/tmorais/software-factory/internal/workorder/pgstore"
)

type countedRunner struct {
	api.TemporalRunner
	starts *atomic.Int32
}

func (r countedRunner) Start(ctx context.Context, wo workorder.WorkOrder) (string, error) {
	if strings.EqualFold(wo.Target.Repo, killswitch.DefaultSelfRepo) {
		r.starts.Add(1)
	}
	return r.TemporalRunner.Start(ctx, wo)
}

func restartOrder(t *testing.T, id, repo string) []byte {
	t.Helper()
	cfg := wocompile.DefaultConfig()
	wo := workorder.WorkOrder{
		SchemaVersion: workorder.SchemaVersion,
		ID:            id,
		Tenant:        cfg.Tenant,
		Target:        workorder.Target{Repo: repo, BaseBranch: cfg.BaseBranch},
		WorkClass:     workorder.ClassBugfix,
		AutonomyLevel: workorder.A2,
		IntentRef:     "aidlc/spaces/self/intent.md",
		Plan:          workorder.Plan{Units: []string{"unit-1"}, VerificationCommand: "make verify"},
		Policy: workorder.Policy{
			RiskCeiling:    workorder.RiskLow,
			ForbiddenPaths: slices.Concat(cfg.ForbiddenAlways, cfg.ForbiddenFirst),
			Budget:         workorder.Budget{Tier: cfg.BudgetTier, MaxUSD: cfg.BudgetUSD[workorder.ClassBugfix]},
		},
		Provenance: workorder.Provenance{RequestedBy: workorder.SourceHuman, Principal: cfg.Principal},
	}
	b, err := json.Marshal(wo)
	require.NoError(t, err)
	return b
}

// spec: S109-7
// spec: S162-1
// spec: S49-1
// spec: S114-1
func TestSelfAdmissionRestart(t *testing.T) {
	for _, args := range [][]string{{"info"}, {"compose", "version"}} {
		if err := exec.Command("docker", args...).Run(); err != nil {
			t.Skipf("Docker %v unavailable: %v", args, err)
		}
	}
	compose := restartProject(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var starts atomic.Int32
	var winner, runID string
	phase := func(t *testing.T, recovered bool) {
		runner, store, handler := startAdmission(t, ctx, compose, &starts)
		tc := runner.Client

		race := func(expected int, ids ...string) string {
			results := make([]*httptest.ResponseRecorder, len(ids))
			barrier := make(chan struct{})
			var ready, wg sync.WaitGroup
			ready.Add(len(ids))
			for i, id := range ids {
				repo := killswitch.DefaultSelfRepo
				if i%2 == 1 {
					repo = strings.ToUpper(repo)
				}
				req := asOwner(httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/workorders", bytes.NewReader(restartOrder(t, id, repo))))
				results[i] = httptest.NewRecorder()
				wg.Go(func() { ready.Done(); <-barrier; handler.ServeHTTP(results[i], req) })
			}
			ready.Wait()
			close(barrier)
			wg.Wait()
			var accepted []string
			for i, r := range results {
				if r.Code == http.StatusAccepted {
					accepted = append(accepted, ids[i])
					continue
				}
				require.Equal(t, http.StatusConflict, r.Code, r.Body.String())
				require.Contains(t, r.Body.String(), workorder.ErrSlotBusy.Error())
				_, err := store.Get(ctx, ids[i])
				require.ErrorIs(t, err, workorder.ErrNotFound)
			}
			require.Len(t, accepted, expected)
			t.Logf("accepted=%v conflicts=%d self starts=%d", accepted, len(ids)-expected, starts.Load())
			if expected == 0 {
				return ""
			}
			return accepted[0]
		}

		gate := func(id string) playbook.State {
			var state playbook.State
			require.EventuallyWithT(t, func(c *assert.CollectT) {
				var err error
				state, err = runner.State(ctx, id)
				require.NoError(c, err)
				require.Equal(c, workorder.StatusAwaitingHuman, state.Status)
			}, 30*time.Second, 250*time.Millisecond)
			return state
		}

		if !recovered {
			winner = race(1, "wo-2026-000101", "wo-2026-000102")
		}
		state := gate(winner)
		rec, err := store.Get(ctx, winner)
		require.NoError(t, err)
		if !recovered {
			runID = rec.RunID
		}
		require.NotEmpty(t, runID)
		require.Equal(t, runID, rec.RunID)
		desc, err := tc.DescribeWorkflowExecution(ctx, winner, "")
		require.NoError(t, err)
		require.Equal(t, runID, desc.WorkflowExecutionInfo.Execution.RunId)
		t.Logf("gated workflow=%s run=%s", winner, runID)
		if !recovered {
			race(0, "wo-2026-000103", "wo-2026-000104")
			require.EqualValues(t, 1, starts.Load())
			return
		}
		race(0, "wo-2026-000105", "wo-2026-000106")
		const other = "wo-2026-000107"
		rr := httptest.NewRecorder()
		body := restartOrder(t, other, "example/unrelated")
		handler.ServeHTTP(rr, asOwner(httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/workorders", bytes.NewReader(body))))
		require.Equal(t, http.StatusAccepted, rr.Code, rr.Body.String())
		gate(other)
		require.EqualValues(t, 1, starts.Load())

		// Reject the original at its bound head and wait for Temporal completion before racing again.
		decision := playbook.HumanDecision{By: "test", HeadSHA: state.HeadSHA}
		require.NoError(t, tc.SignalWorkflow(ctx, winner, runID, playbook.SignalHumanDecision, decision))
		var result playbook.State
		require.NoError(t, tc.GetWorkflow(ctx, winner, runID).Get(ctx, &result))
		require.Equal(t, workorder.StatusRejected, result.Status)
		next := race(1, "wo-2026-000108", "wo-2026-000109")
		gate(next)
		require.EqualValues(t, 2, starts.Load())
	}
	if !t.Run("before", func(t *testing.T) { phase(t, false) }) {
		return
	}
	compose(t, "down")
	t.Run("after", func(t *testing.T) { phase(t, true) })
}

func startAdmission(t *testing.T, ctx context.Context, compose func(*testing.T, ...string) string, starts *atomic.Int32) (countedRunner, *pgstore.Store, http.Handler) {
	t.Helper()
	compose(t, "up", "-d", "--wait", "postgres", "temporal")
	dsn := "postgres://factory:factory@" + compose(t, "port", "postgres", "5432") + "/factory?sslmode=disable"
	var store *pgstore.Store
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		var err error
		store, err = pgstore.Open(ctx, dsn)
		require.NoError(c, err)
	}, 30*time.Second, 250*time.Millisecond)
	t.Cleanup(store.Close)
	audit, err := pgaudit.Open(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(audit.Close)
	t.Cleanup(func() {
		report, err := audit.Verify(ctx)
		require.NoError(t, err)
		require.Positive(t, report.Rows)
		require.Nil(t, report.Broken)
	})
	tc, err := client.DialContext(ctx, client.Options{HostPort: compose(t, "port", "temporal", "7233")})
	require.NoError(t, err)
	t.Cleanup(tc.Close)
	// Advertise the eligible profile only inside this handler. All external effects are fake.
	modes := api.AdapterModes{
		Agent: "http", CI: "container", Risk: "rules", Lander: "github", Policy: "cedar",
		Store: "postgres", Audit: "postgres", GitHubAuth: "github-app", OTLP: true, PinnedModel: true,
	}
	runner := countedRunner{api.TemporalRunner{Client: tc, Config: playbook.DefaultConfig()}, starts}
	for _, queue := range modes.WorkerQueues() {
		w := worker.New(tc, queue, worker.Options{})
		w.RegisterWorkflow(playbook.Workflow)
		w.RegisterActivity(&playbook.Activities{P: playbook.Ports{
			Kill: killswitch.Static{}, Agent: &fakes.Agent{}, CI: &fakes.CI{}, Risk: fakes.Risk{Level: workorder.RiskLow},
			Lander: fakes.Lander{}, Audit: audit, Store: store,
		}})
		require.NoError(t, w.Start())
		t.Cleanup(w.Stop)
	}
	require.Eventually(t, func() bool { return runner.SelfHostingReady(ctx) }, 30*time.Second, 250*time.Millisecond)
	handler := (&api.Server{
		Log: slog.Default(), Store: store, Runner: runner, Now: time.Now, Adapters: modes,
		SelfModel: func(context.Context) error { return nil },
		Decisions: ownerAuth,
	}).Handler()
	return runner, store, handler
}
