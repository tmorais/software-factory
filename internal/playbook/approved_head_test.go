package playbook_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

func (h *harness) review(t *testing.T, send func(playbook.HumanDecision)) {
	h.env.RegisterDelayedCallback(func() {
		v, err := h.env.QueryWorkflow(playbook.QueryState)
		require.NoError(t, err)
		var st playbook.State
		require.NoError(t, v.Get(&st))
		send(playbook.HumanDecision{HeadSHA: st.HeadSHA, By: "reviewer", ProofRef: strings.Repeat("f", 64), Approve: true})
	}, time.Hour)
}

type wrongCI struct{ playbook.CI }

func (wrongCI) Checks(context.Context, workorder.WorkOrder, string) (playbook.ChecksResult, error) {
	return playbook.ChecksResult{Passed: true, HeadSHA: strings.Repeat("c", 40)}, nil
}

// spec: S111-3
// spec: S164-1
func TestApprovedHeadEvidence(t *testing.T) {
	for _, tc := range []string{"approve", "policy allows", "reject", "timeout", "wrong CI", "legacy"} {
		t.Run(tc, func(t *testing.T) {
			w := selfWO(workorder.A2)
			l := &updateLander{}
			ports := playbook.Ports{Lander: l}
			if tc == "policy allows" {
				ports.Gate = stubGate{d: playbook.GateDecision{Outcome: playbook.GateAllowLand}}
			}
			if tc == "wrong CI" {
				ports.CI = wrongCI{}
			}
			h := newHarness(t, w, ports)
			if tc == "legacy" {
				h.env.OnGetVersion("approved-head-v1", workflow.DefaultVersion, 1).Return(workflow.DefaultVersion)
			}
			h.review(t, func(d playbook.HumanDecision) {
				signal := func(x playbook.HumanDecision) { h.env.SignalWorkflow(playbook.SignalHumanDecision, x) }
				bad := d
				bad.HeadSHA = ""
				signal(bad)
				bad.HeadSHA = strings.Repeat("c", 40)
				signal(bad)
				bad = d
				bad.ProofRef = ""
				signal(bad)
				bad = d
				bad.By = " "
				signal(bad)
				if tc == "reject" {
					d.Approve = false
					d.ProofRef = ""
				}
				if tc != "timeout" && tc != "legacy" {
					signal(d)
				}
			})
			st := h.run(t, w)
			switch tc {
			case "wrong CI":
				require.Equal(t, workorder.StatusFailed, st.Status)
				require.NotContains(t, h.auditTypes(), "gate.human-requested")
			case "reject", "timeout":
				require.Equal(t, workorder.StatusRejected, st.Status)
				if tc == "reject" {
					require.NotNil(t, st.Decision)
					require.False(t, st.Decision.Approve)
				} else {
					require.Nil(t, st.Decision)
				}
			default:
				require.Equal(t, workorder.StatusLanded, st.Status, st.Reason)
				require.Len(t, l.requests, 1)
				r := l.requests[0]
				if tc == "legacy" {
					require.Nil(t, r.Decision)
					return
				}
				require.NotContains(t, h.auditTypes(), "gate.green-lane")
				require.Equal(t, st.Decision, r.Decision)
				require.True(t, r.Decision.Approves(st.HeadSHA, "reviewer"))
				require.NotEqual(t, st.HeadSHA, st.MergeSHA)
				require.Contains(t, h.auditTypes(), "land.completed")
				for _, ev := range h.audit.Events {
					switch ev.Type {
					case "gate.human-decided":
						require.Equal(t, map[string]string{"head_sha": st.HeadSHA, "proof_ref": st.Decision.ProofRef, "by": "reviewer", "approve": "true"}, ev.Attrs)
					case "land.completed":
						require.Equal(t, st.HeadSHA, ev.Attrs["landed_sha"])
						require.Equal(t, st.MergeSHA, ev.Attrs["merge_sha"])
					}
				}
				return
			}
			require.Empty(t, l.requests)
			require.Empty(t, st.MergeSHA)
		})
	}
}

type terminalLand string

func (kind terminalLand) Land(_ context.Context, r playbook.LandRequest) (playbook.LandResult, error) {
	switch kind {
	case "wrong":
		return playbook.LandResult{LandedSHA: strings.Repeat("c", 40), MergeSHA: strings.Repeat("d", 40)}, nil
	case "same":
		return playbook.LandResult{LandedSHA: r.HeadSHA, MergeSHA: r.HeadSHA}, nil
	case "empty":
		return playbook.LandResult{LandedSHA: r.HeadSHA}, nil
	default:
		return playbook.LandResult{}, temporal.NewNonRetryableApplicationError(killswitch.SelfHostingFlag, string(kind), nil)
	}
}

// spec: S111-6
// spec: S164-4
func TestLandingTerminalEvidence(t *testing.T) {
	for _, kind := range []terminalLand{"wrong", "same", "empty", "KillSwitch", "BaseProtection"} {
		t.Run(string(kind), func(t *testing.T) {
			w := selfWO(workorder.A2)
			h := newHarness(t, w, playbook.Ports{Lander: kind})
			h.review(t, func(d playbook.HumanDecision) { h.env.SignalWorkflow(playbook.SignalHumanDecision, d) })
			st := h.run(t, w)
			if kind == "KillSwitch" {
				require.Equal(t, workorder.StatusHalted, st.Status)
				require.Contains(t, h.auditTypes(), "land.halted")
				for _, ev := range h.audit.Events {
					if ev.Type == "land.halted" {
						require.Equal(t, map[string]string{"step": "land", "flag": killswitch.SelfHostingFlag}, ev.Attrs)
					}
				}
			} else {
				require.Equal(t, workorder.StatusFailed, st.Status)
			}
			require.Zero(t, st.AutoFixes)
			require.Empty(t, st.MergeSHA)
			require.NotContains(t, h.auditTypes(), "land.completed")
		})
	}
}
