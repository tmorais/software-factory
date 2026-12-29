package agenthttp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/tmorais/software-factory/internal/cicontainer"
	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/secretscan"
	"github.com/tmorais/software-factory/internal/workorder"
)

// Hybrid separates the tool-free frontier endpoint from the local writer.
type Hybrid struct {
	FrontierURL string
	CI          *cicontainer.CI
}

// KillSwitch reads every flag that can stop a Work Order: global, class and self-hosting.
type KillSwitch interface {
	killswitch.Checker
	killswitch.TargetChecker
}

// checkKill is the fail-closed gate inside an agent activity (spec 248, ADR-0012): before each
// hybrid stage, every push and opening the PR. A missing checker or an unreadable flag is killed.
func (r *Runner) checkKill(ctx context.Context, wo workorder.WorkOrder) error {
	if r.Kill == nil {
		return forge.NonRetryable("KillSwitch", fmt.Errorf("missing kill switch"))
	}
	killed, reason, err := r.Kill.Killed(ctx, string(wo.WorkClass))
	if err == nil && !killed {
		killed, reason, err = r.Kill.KilledForRepo(ctx, wo.Target.Repo)
	}
	if err != nil || killed {
		return forge.NonRetryable("KillSwitch", fmt.Errorf("kill switch on: %s (%v)", reason, err))
	}
	return nil
}

func (r *Runner) execute(ctx context.Context, g forge.Git, wo workorder.WorkOrder, task, tree, branch string, spent float64) (agentResponse, error) {
	h := r.Hybrid
	if h == nil {
		return r.invoke(ctx, wo, task, tree, spent)
	}
	total := agentResponse{costKnown: true}
	if h.CI == nil || h.CI.CIRoot == "" || h.CI.RunnerURL == "" || h.FrontierURL == "" {
		return total, forge.NonRetryable("HybridConfig", fmt.Errorf("hybrid requires frontier and ci-runner"))
	}
	remaining := wo.Policy.Budget.MaxUSD - spent
	stage := func(role, prompt string) (string, error) {
		if remaining <= total.CostUSD {
			return "", forge.NonRetryable("BudgetExhausted", fmt.Errorf("no budget for %s", role))
		}
		if err := r.checkKill(ctx, wo); err != nil {
			return "", err
		}
		url := h.FrontierURL
		payload := map[string]any{"work_order_id": wo.ID, "role": role, "task": prompt, "remaining_usd": remaining - total.CostUSD}
		if role == "implement" {
			url = r.AgentURL
			payload["workspace"] = tree
			payload["work_order"] = wo
		}
		ar, err := r.call(ctx, url, payload, wo.ID, role)
		total.CostUSD += ar.CostUSD
		total.costKnown = ar.costKnown
		if err != nil {
			return "", err
		}
		provider := "anthropic/"
		if role == "implement" {
			provider = "ollama/"
		}
		if !strings.HasPrefix(ar.Model, provider) || ar.Model == provider {
			return "", forge.NonRetryable("HybridProvider", fmt.Errorf("unexpected %s provider", role))
		}
		if total.CostUSD > remaining {
			return "", forge.NonRetryable("BudgetExceeded", fmt.Errorf("budget exceeded at %s", role))
		}
		if total.Model != "" {
			total.Model += " → "
		}
		total.Model += ar.Model
		return strings.TrimSpace(ar.Summary), nil
	}
	// Keep Auto-Fix logs on the local side.
	goal, err := TaskFor(wo)
	if err != nil {
		return total, err
	}
	plan, err := stage("plan", goal)
	if err != nil {
		return total, err
	}
	summary, err := stage("implement", task+"\nImplementation plan:\n"+plan)
	if err != nil {
		return total, err
	}
	total.Summary = summary
	if err = r.checkKill(ctx, wo); err != nil {
		return total, err
	}
	id, diff, err := r.verify(ctx, g, wo, branch)
	if err != nil {
		return total, err
	}
	verdict, err := stage("review", fmt.Sprintf("Task:\n%s\nPlan:\n%s\nVerified tree %s passed. Patch:\n%s", goal, plan, id, diff))
	if err != nil {
		return total, err
	}
	if verdict != "APPROVE" {
		return total, forge.NonRetryable("ReviewBlocked", fmt.Errorf("frontier did not approve tree %s", id))
	}
	total.reviewedTree = id
	return total, nil // commitAndPush checks again before the push
}

// Freeze the index once. CI gets a separate copy and commitAndPush never
// re-stages the worker's mutable workspace after review.
func (r *Runner) verify(ctx context.Context, g forge.Git, wo workorder.WorkOrder, branch string) (string, string, error) {
	h := r.Hybrid
	if _, err := g.Run(ctx, "add", "--all"); err != nil {
		return "", "", err
	}
	id, err := g.Run(ctx, "write-tree")
	if err != nil {
		return "", "", err
	}
	if err := r.screen(ctx, wo, g, branch); err != nil {
		return "", "", err
	}
	diff, err := g.StagedPatch(ctx)
	if err != nil {
		return "", "", err
	}
	if diff == "" || len(diff) > 64000 || !utf8.ValidString(diff) || strings.Contains(diff, "GIT binary patch") {
		return "", "", forge.NonRetryable("UnreviewablePatch", fmt.Errorf("empty, oversized or binary patch"))
	}
	// The frontier sees removals and diff headers as well as additions.
	for _, rule := range secretscan.Rules {
		if rule.Re.MatchString(diff) {
			return "", "", r.refuse(ctx, wo, branch, &refusal{kind: "secret", findings: []string{"secret pattern " + rule.Name + " in outbound patch"}})
		}
	}
	dir, err := os.MkdirTemp(h.CI.CIRoot, "hybrid-")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(dir)
	if _, err = g.Run(ctx, "checkout-index", "--all", "--prefix="+dir+string(filepath.Separator)); err != nil {
		return "", "", err
	}
	return id, diff, h.CI.VerifyTree(ctx, wo, id, dir)
}
