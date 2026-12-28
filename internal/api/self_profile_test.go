package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tmorais/software-factory/internal/wocompile"
	"github.com/tmorais/software-factory/internal/workorder"
)

// selfFixture is a compiler-shaped order for the self repo: the full guardrail union,
// `make verify` and the class cap from wocompile.DefaultConfig.
func selfFixture(class workorder.WorkClass, level workorder.AutonomyLevel) workorder.WorkOrder {
	cfg := wocompile.DefaultConfig()
	return workorder.WorkOrder{
		SchemaVersion: workorder.SchemaVersion,
		ID:            "wo-2026-000157",
		Tenant:        cfg.Tenant,
		Target:        workorder.Target{Repo: cfg.Repo, BaseBranch: cfg.BaseBranch},
		WorkClass:     class,
		AutonomyLevel: level,
		IntentRef:     "aidlc/spaces/self/intent.md",
		Plan:          workorder.Plan{Units: []string{"unit-1"}, VerificationCommand: "make verify"},
		Policy: workorder.Policy{
			RiskCeiling:    workorder.RiskLow,
			ForbiddenPaths: slices.Concat(cfg.ForbiddenAlways, cfg.ForbiddenFirst),
			Budget:         workorder.Budget{Tier: cfg.BudgetTier, MaxUSD: cfg.BudgetUSD[class]},
		},
		Provenance: workorder.Provenance{RequestedBy: workorder.SourceHuman, Principal: cfg.Principal},
	}
}

var realAdapters = AdapterModes{Agent: "http", CI: "container", Risk: "rules", Lander: "github", Policy: "cedar", Store: "postgres", Audit: "postgres", GitHubAuth: "github-app", OTLP: true, PinnedModel: true}

// postSelf sends wo to both endpoints and requires the same status from each; a rejected order
// must leave no row and start nothing. It returns the create response body.
func postSelf(t *testing.T, wo workorder.WorkOrder, want int) string {
	t.Helper()
	b, err := json.Marshal(wo)
	require.NoError(t, err)
	s, runner, store := newServer()
	s.Adapters = realAdapters
	h := s.Handler()
	v := do(h, "POST", "/v1/workorders:validate", b)
	c := do(h, "POST", "/v1/workorders", b)
	wantValidate := want
	if want == http.StatusAccepted {
		wantValidate = http.StatusOK
	}
	require.Equal(t, wantValidate, v.Code, v.Body.String())
	require.Equal(t, want, c.Code, c.Body.String())
	if want == http.StatusAccepted {
		require.Equal(t, []string{wo.ID}, runner.started)
		_, err = store.Get(context.Background(), wo.ID)
		require.NoError(t, err)
	} else {
		require.Empty(t, runner.started)
		_, err = store.Get(context.Background(), wo.ID)
		require.ErrorIs(t, err, workorder.ErrNotFound)
		require.Equal(t, v.Body.String(), c.Body.String())
	}
	return c.Body.String()
}

// spec: S109-1
// spec: S157-1
// spec: S49-4
func TestSelfAdmissionClass(t *testing.T) {
	levels := []workorder.AutonomyLevel{workorder.A0, workorder.A1, workorder.A2, workorder.A3, workorder.A4}
	for _, repo := range []string{"tmorais/software-factory", "TMorais/Software-Factory"} {
		for class, ceiling := range workorder.MaxAutonomy {
			for _, level := range levels {
				wo := selfFixture(class, level)
				wo.Target.Repo = repo
				t.Run(fmt.Sprintf("%s/%s/%s", repo, class, level), func(t *testing.T) {
					featureLike := class == workorder.ClassFeature || class == workorder.ClassRefactor
					switch {
					case level == workorder.A2 && (featureLike || class == workorder.ClassBugfix):
						postSelf(t, wo, http.StatusAccepted)
					case featureLike && level.Rank() > ceiling.Rank():
						require.Contains(t, postSelf(t, wo, http.StatusBadRequest), "ceiling A2")
					default:
						postSelf(t, wo, http.StatusUnprocessableEntity)
					}
				})
			}
		}
	}
	// Ordinary targets keep their 422 and their A3 acceptance.
	s, runner, _ := newServer()
	h := s.Handler()
	wo := selfFixture(workorder.ClassDependencyUpgrade, workorder.A3)
	wo.Target.Repo = "acme/other"
	b, _ := json.Marshal(wo)
	require.Equal(t, http.StatusAccepted, do(h, "POST", "/v1/workorders", b).Code)
	require.Len(t, runner.started, 1)
	wo = selfFixture(workorder.ClassFeature, workorder.A3)
	wo.ID = "wo-2026-000158"
	wo.Target.Repo = "acme/other"
	b, _ = json.Marshal(wo)
	rr := do(h, "POST", "/v1/workorders", b)
	require.Equal(t, http.StatusUnprocessableEntity, rr.Code)
	require.Contains(t, rr.Body.String(), "charter ceiling")
}

// spec: S109-2
// spec: S157-2
func TestSelfAdmissionPolicy(t *testing.T) {
	cfg := wocompile.DefaultConfig()
	union := slices.Concat(cfg.ForbiddenAlways, cfg.ForbiddenFirst)
	rejected := func(t *testing.T, wo workorder.WorkOrder, field string) {
		t.Helper()
		require.Contains(t, postSelf(t, wo, http.StatusUnprocessableEntity), field)
	}

	for i, entry := range union {
		t.Run("omit "+entry, func(t *testing.T) {
			wo := selfFixture(workorder.ClassFeature, workorder.A2)
			wo.Policy.ForbiddenPaths = slices.Delete(slices.Clone(union), i, i+1)
			rejected(t, wo, "policy.forbidden_paths")
		})
		t.Run("narrow "+entry, func(t *testing.T) {
			wo := selfFixture(workorder.ClassBugfix, workorder.A2)
			wo.Policy.ForbiddenPaths = slices.Clone(union)
			wo.Policy.ForbiddenPaths[i] = strings.TrimSuffix(entry, "**") + "sub/**"
			rejected(t, wo, "policy.forbidden_paths")
		})
	}
	t.Run("reordered with extras", func(t *testing.T) {
		wo := selfFixture(workorder.ClassFeature, workorder.A2)
		half := len(union) / 2
		wo.Policy.ForbiddenPaths = slices.Concat(union[half:], []string{"extra/**"}, union[:half])
		postSelf(t, wo, http.StatusAccepted)
	})
	t.Run("empty set", func(t *testing.T) {
		wo := selfFixture(workorder.ClassBugfix, workorder.A2)
		wo.Policy.ForbiddenPaths = nil
		rejected(t, wo, "policy.forbidden_paths")
	})

	for _, cmd := range []string{"make verify; rm -rf /", "make verify ", " make verify", "make  verify", "make test", "MAKE verify", "make verify && true"} {
		t.Run("command "+cmd, func(t *testing.T) {
			wo := selfFixture(workorder.ClassBugfix, workorder.A2)
			wo.Plan.VerificationCommand = cmd
			rejected(t, wo, "plan.verification_command")
		})
	}

	for class, capUSD := range map[workorder.WorkClass]float64{workorder.ClassFeature: 15, workorder.ClassRefactor: 15, workorder.ClassBugfix: 8} {
		for _, tc := range []struct {
			usd  float64
			want int
		}{
			{capUSD - 0.01, http.StatusAccepted}, {capUSD, http.StatusAccepted}, {capUSD + 0.01, http.StatusUnprocessableEntity},
			{0.01, http.StatusAccepted}, {0, http.StatusUnprocessableEntity}, {-1, http.StatusUnprocessableEntity},
		} {
			t.Run(fmt.Sprintf("%s $%.2f", class, tc.usd), func(t *testing.T) {
				wo := selfFixture(class, workorder.A2)
				wo.Policy.Budget.MaxUSD = tc.usd
				if tc.want == http.StatusAccepted {
					postSelf(t, wo, tc.want)
					return
				}
				rejected(t, wo, "policy.budget.max_usd")
			})
		}
	}
}
