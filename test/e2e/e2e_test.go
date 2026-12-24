// End-to-end smoke test: a real (in-process) Temporal server, the real worker
// registration, the Factory API over HTTP, flagd-style kill switch via
// OpenFeature's in-memory provider. Lives in its own module so the Temporal
// server dependency tree stays out of the main module.
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/open-feature/go-sdk/openfeature"
	"github.com/open-feature/go-sdk/openfeature/memprovider"
	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/history/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/server/temporaltest"

	"github.com/tmorais/software-factory/internal/api"
	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/lander"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	"github.com/tmorais/software-factory/internal/wocompile"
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
		killswitch.GlobalFlag:                      mk(killswitch.GlobalFlag, killGlobal),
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
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: time.Now, Decisions: ownerAuth}).Handler()
	ts := httptest.NewServer(h)
	defer ts.Close()

	body, err := os.ReadFile("../../examples/workorders/dependency-upgrade.json")
	require.NoError(t, err)
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/v1/workorders", bytes.NewReader(body))
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(asOwner(req))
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

// spec: S111-6
// spec: S164-4
// spec: S111-5
// spec: S164-3
// spec: S49-1
// spec: S114-1
// spec: S49-13
// spec: S114-13
func TestApprovedHeadReplay(t *testing.T) {
	replay := worker.NewWorkflowReplayer()
	replay.RegisterWorkflow(playbook.Workflow)
	// Synthetic A2 approval without head or proof recorded at e8be0b3.
	// Worker identities, activity inputs and execution IDs were removed.
	require.NoError(t, replay.ReplayWorkflowHistoryFromJSONFile(nil, "testdata/pre-approved-head.json"))
	for _, fixes := range []int{0, 1} {
		t.Run(fmt.Sprintf("repairs=%d", fixes), func(t *testing.T) {
			server := temporaltest.NewServer(temporaltest.WithT(t))
			tc := server.GetDefaultClient()
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			store := workorder.NewMemoryStore()
			compiled, err := wocompile.Compile(wocompile.Input{
				ID: "wo-2026-000164", Issue: wocompile.Issue{Number: 164, Title: "Feature", Labels: []string{"feature"}},
				SpecPath: "docs/specs/164-feature.md", Config: wocompile.DefaultConfig(),
				SpecText: `# Spec 164: Feature

| Field | Value |
|---|---|
| Issue | #164 |
| Status | Approved |

## Scenarios

### S164-1: restart
- **Given** an approved feature
- **When** the worker restarts
- **Then** the same PR is reviewed
- **Test level:** e2e

## Open questions
None.
`,
			})
			require.NoError(t, err)
			wo := compiled.WorkOrder
			require.Equal(t, workorder.A2, wo.AutonomyLevel)
			require.Equal(t, workorder.ClassFeature, wo.WorkClass)
			require.Equal(t, killswitch.DefaultSelfRepo, wo.Target.Repo)
			_, err = store.Create(ctx, wo)
			require.NoError(t, err)
			var head atomic.Value
			var updates, merges atomic.Int32
			squash := strings.Repeat("a", 40)
			gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				path := r.URL.Path
				switch {
				case strings.Contains(path, "/compare/"):
					fmt.Fprintf(w, `{"behind_by":%d}`, fixes-int(updates.Load()))
				case r.Method == "GET":
					fmt.Fprintf(w, `{"number":1,"state":"open","head":{"sha":%q},"base":{"ref":"main"}}`, head.Load())
				case strings.HasSuffix(path, "/update-branch"):
					updates.Add(1)
					head.Store(strings.Repeat("b", 40))
					w.WriteHeader(http.StatusAccepted)
				case strings.HasSuffix(path, "/merge"):
					var body map[string]any
					if json.NewDecoder(r.Body).Decode(&body) != nil || body["sha"] != head.Load() || body["merge_method"] != "squash" {
						t.Error("unpinned merge")
					}
					merges.Add(1)
					fmt.Fprintf(w, `{"merged":true,"sha":%q}`, squash)
				default:
					http.NotFound(w, r)
				}
			}))
			defer gh.Close()
			l := &lander.Lander{GitHubAPI: gh.URL, Tokens: forge.StaticToken("fake"), Kill: killswitch.Static{}, CI: &fakes.CI{FailFirst: fixes}, Locker: &lander.MemLocker{}}
			agent := &countedAgent{}
			audit := &fakes.Audit{}
			startWorker := func() worker.Worker {
				w := worker.New(tc, playbook.TaskQueue, worker.Options{})
				w.RegisterWorkflow(playbook.Workflow)
				w.RegisterActivity(&playbook.Activities{P: playbook.Ports{Kill: killswitch.Static{}, Agent: agent, CI: &fakes.CI{}, Risk: fakes.Risk{Level: workorder.RiskLow}, Lander: l, Audit: audit, Store: store}})
				require.NoError(t, w.Start())
				return w
			}
			w := startWorker()
			defer func() {
				if w != nil {
					w.Stop()
				}
			}()
			const reviewer = "agent://reviewer/pr-reviewer@software-factory"
			run, err := tc.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: wo.ID, TaskQueue: playbook.TaskQueue}, playbook.Workflow, playbook.Input{WorkOrder: wo, Config: playbook.DefaultConfig()})
			require.NoError(t, err)
			waitAtGate := func(fixes int) playbook.State {
				t.Helper()
				gateCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				defer cancel()
				tick := time.NewTicker(30 * time.Millisecond)
				defer tick.Stop()
				var last playbook.State
				var lastErr error
				for {
					v, err := tc.QueryWorkflow(gateCtx, wo.ID, run.GetRunID(), playbook.QueryState)
					if err == nil {
						var state playbook.State
						if err = v.Get(&state); err == nil {
							last = state
							if state.Status == workorder.StatusAwaitingHuman && state.AutoFixes == fixes {
								return state
							}
						}
					}
					if err != nil {
						lastErr = err
					}
					select {
					case <-gateCtx.Done():
						t.Fatalf("run %s waiting for gate after %d repairs: %v; last query/decode error: %v; last state: %+v", run.GetRunID(), fixes, gateCtx.Err(), lastErr, last)
					case <-tick.C:
					}
				}
			}
			var st playbook.State
			for i := 0; i <= fixes; i++ {
				st = waitAtGate(i)
				if i == 0 {
					before := st.HeadSHA
					require.NotEmpty(t, before)
					require.Equal(t, 1, st.PRNumber)
					require.Zero(t, merges.Load())
					// The status changes before gate audit completes. Stop only once
					// Temporal has committed the review timer and the workflow is idle.
					history := tc.GetWorkflowHistory(ctx, wo.ID, run.GetRunID(), true, enums.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
					for {
						require.True(t, history.HasNext(), "workflow closed before the review timer")
						event, err := history.Next()
						require.NoError(t, err)
						if timer := event.GetTimerStartedEventAttributes(); timer != nil && timer.GetStartToFireTimeout().AsDuration() == playbook.DefaultConfig().HumanGateTimeout {
							break
						}
					}
					w.Stop()
					w = nil
					// Route the next query to the replacement worker for full replay.
					_, err = tc.WorkflowService().ResetStickyTaskQueue(ctx, &workflowservice.ResetStickyTaskQueueRequest{
						Namespace: server.GetDefaultNamespace(),
						Execution: &commonpb.WorkflowExecution{WorkflowId: wo.ID, RunId: run.GetRunID()},
					})
					require.NoError(t, err)
					w = startWorker()
					recovered := waitAtGate(i)
					require.Equal(t, before, recovered.HeadSHA)
					require.Equal(t, st.PRNumber, recovered.PRNumber)
				}
				head.Store(st.HeadSHA)
				d := playbook.HumanDecision{By: reviewer, Approve: true, HeadSHA: st.HeadSHA, ProofRef: fmt.Sprintf("%064x", i+1)}
				require.NoError(t, tc.SignalWorkflow(ctx, wo.ID, run.GetRunID(), playbook.SignalHumanDecision, d))
			}
			require.NoError(t, run.Get(ctx, &st))
			require.Equal(t, workorder.StatusLanded, st.Status, st.Reason)
			require.Equal(t, squash, st.MergeSHA)
			require.Equal(t, "approved by "+reviewer, st.Reason)
			require.EqualValues(t, 1, agent.calls.Load())
			var gates, checks int
			for _, ev := range audit.Events {
				if ev.Type == "checks.passed" {
					checks++
				}
				if ev.Type == "gate.decided" {
					require.Equal(t, "require-human", ev.Attrs["outcome"])
					gates++
				}
			}
			require.Positive(t, checks)
			require.Equal(t, fixes+1, gates)
			require.EqualValues(t, fixes, updates.Load())
			require.EqualValues(t, 1, merges.Load())
			it := tc.GetWorkflowHistory(ctx, wo.ID, run.GetRunID(), false, enums.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
			h := &history.History{}
			for it.HasNext() {
				e, err := it.Next()
				require.NoError(t, err)
				h.Events = append(h.Events, e)
			}
			require.NoError(t, replay.ReplayWorkflowHistory(nil, h))
		})
	}
}

// spec: S248-8
// Histories recorded at f1b7e4a, where a killed agent or Auto-Fix step ended the Work Order
// failed. Host, worker and execution identities (also inside base64 payloads) and activity
// inputs were removed.
func TestPreKillPushReplay(t *testing.T) {
	replay := worker.NewWorkflowReplayer()
	replay.RegisterWorkflow(playbook.Workflow)
	for _, step := range []string{"agent", "autofix"} {
		t.Run(step, func(t *testing.T) {
			require.NoError(t, replay.ReplayWorkflowHistoryFromJSONFile(nil, "testdata/pre-kill-push-"+step+".json"))
		})
	}
}

type countedAgent struct {
	fakes.Agent
	calls atomic.Int32
}

func (a *countedAgent) Run(ctx context.Context, req playbook.AgentRequest) (playbook.AgentResult, error) {
	a.calls.Add(1)
	return a.Agent.Run(ctx, req)
}
