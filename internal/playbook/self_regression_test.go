package playbook_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tmorais/software-factory/internal/api"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	"github.com/tmorais/software-factory/internal/workorder"
)

// spec: S49-6
// spec: S114-6
func TestSelfFailedAutoFixBudget(t *testing.T) {
	w := selfWO(workorder.A2)
	w.WorkClass = workorder.ClassFeature
	w.Policy.Budget.MaxUSD = 6
	land := &updateLander{}
	h := newHarness(t, w, playbook.Ports{
		Agent:  &fakes.Agent{CostUSD: 5, Fail: []error{nil, known(2)}},
		CI:     &fakes.CI{FailFirst: 1},
		Lander: land,
	})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusHalted, st.Status)
	require.Equal(t, 7.0, st.SpentUSD)
	require.Equal(t, "budget exceeded: spent $7.00 of $6.00", st.Reason)
	events := h.attemptEvents()
	require.Len(t, events, 1)
	require.Equal(t, "autofix-1#1", events[0].Attrs["attempt_id"])
	require.Equal(t, "2.00", events[0].Attrs["cost_usd"])
	require.NotContains(t, h.auditTypes(), "autofix.pushed")
	require.Empty(t, land.requests)
}

// spec: S49-9
// spec: S114-9
func TestSelfApprovalTimelineAndLand(t *testing.T) {
	w := selfWO(workorder.A2)
	w.WorkClass = workorder.ClassFeature
	land := &updateLander{}
	h := newHarness(t, w, playbook.Ports{Lander: land})
	var approval playbook.HumanDecision
	h.review(t, func(d playbook.HumanDecision) {
		d.By = "agent://reviewer/pr-reviewer@software-factory"
		approval = d
		h.env.SignalWorkflow(playbook.SignalHumanDecision, d)
	})
	st := h.run(t, w)
	require.Equal(t, workorder.StatusLanded, st.Status)
	require.Len(t, land.requests, 1)
	req := land.requests[0]
	require.Equal(t, approval.HeadSHA, req.HeadSHA)
	require.Equal(t, approval.By, req.Approver)
	require.Equal(t, approval.ProofRef, req.Decision.ProofRef)
	want := map[string]string{
		"approve": "true", "by": approval.By,
		"head_sha": approval.HeadSHA, "proof_ref": approval.ProofRef,
	}
	var decisions []map[string]string
	for _, event := range h.audit.Events {
		if event.Type == "gate.human-decided" {
			decisions = append(decisions, event.Attrs)
		}
	}
	require.Len(t, decisions, 1)
	require.Subset(t, decisions[0], want)

	server := api.Server{Store: h.store, Audit: h.audit}
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/v1/workorders/"+w.ID+"/timeline", nil))
	require.Equal(t, 200, rec.Code)
	var timeline api.Timeline
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &timeline))
	var deciders []string
	for _, event := range timeline.Events {
		if event.Type == "gate.human-decided" {
			require.Subset(t, event.Attrs, want)
			deciders = append(deciders, event.Attrs["by"])
		}
	}
	require.Equal(t, []string{approval.By}, deciders)
}

// spec: S49-11
// spec: S114-11
func TestSelfVerificationDenial(t *testing.T) {
	for id, facts := range map[string]playbook.DiffFacts{
		"tests-weakened":       {TestsWeakened: 1},
		"verification-changed": {VerificationChanged: true},
	} {
		t.Run(id, func(t *testing.T) {
			w := selfWO(workorder.A2)
			w.WorkClass = workorder.ClassFeature
			land := &updateLander{}
			h := newHarness(t, w, playbook.Ports{Gate: cedarGate(t), Risk: factsRisk{facts}, Lander: land})
			st := h.run(t, w)
			require.Equal(t, workorder.StatusRejected, st.Status)
			require.Contains(t, st.Reason, id)
			require.Equal(t, "deny", gateEvent(t, h).Attrs["outcome"])
			require.NotContains(t, h.auditTypes(), "gate.human-requested")
			require.Empty(t, land.requests)
		})
	}
}

type consoleRun struct {
	api.Runner
	h *harness
}

func (r consoleRun) State(context.Context, string) (playbook.State, error) {
	q, err := r.h.env.QueryWorkflow(playbook.QueryState)
	if err != nil {
		return playbook.State{}, err
	}
	var st playbook.State
	err = q.Get(&st)
	return st, err
}

// spec: S49-15
// spec: S114-15
func TestSelfTerminalCommentAndConsole(t *testing.T) {
	for _, status := range []workorder.Status{workorder.StatusFailed, workorder.StatusHalted, workorder.StatusRejected} {
		t.Run(string(status), func(t *testing.T) {
			w := selfWO(workorder.A2)
			w.WorkClass = workorder.ClassFeature
			w.Policy.Budget.MaxUSD = 100
			a, comment := fakeCommentAgent(t, 5)
			ci := &fakes.CI{}
			switch status {
			case workorder.StatusFailed:
				ci.FailFirst = 99
			case workorder.StatusHalted:
				w.Policy.Budget.MaxUSD = 4
			}
			land := &reviewLander{}
			h := newHarness(t, w, playbook.Ports{Agent: a, CI: ci, Lander: land})
			if status == workorder.StatusRejected {
				h.review(t, func(d playbook.HumanDecision) {
					d.Approve = false
					d.By = "agent://reviewer/pr-reviewer@software-factory"
					d.Reason = "missing coverage S158-2"
					d.ProofRef = ""
					h.env.SignalWorkflow(playbook.SignalHumanDecision, d)
				})
			}
			st := h.run(t, w)
			require.Equal(t, status, st.Status)
			require.Positive(t, st.PRNumber)
			require.Zero(t, land.calls)
			server := api.Server{Store: h.store, Runner: consoleRun{h: h}}
			rr := httptest.NewRecorder()
			server.Handler().ServeHTTP(rr, httptest.NewRequest("GET", "/v1/workorders/"+w.ID, nil))
			require.Equal(t, 200, rr.Code)
			var response struct{ Run playbook.State }
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))
			require.Equal(t, status, response.Run.Status)
			require.NotEmpty(t, response.Run.Reason)
			require.Equal(t, st.Reason, response.Run.Reason)
			body, _, ok := strings.Cut(comment.Body, "\n\n<!-- factory-terminal:")
			require.True(t, ok)
			require.Equal(t, "Factory Work Order **"+string(status)+"**\n\n    "+response.Run.Reason, body)
		})
	}
}
