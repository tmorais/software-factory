package api

import (
	"fmt"
	"slices"

	"github.com/tmorais/software-factory/internal/wocompile"
	"github.com/tmorais/software-factory/internal/workorder"
)

// selfVerifyCommand is the only verification command a self Work Order may carry.
const selfVerifyCommand = "make verify"

// selfCeilingExceeded reports a feature or refactor above A2, which S49-4 answers with 400
// instead of the generic 422. Every other violation of the self profile stays a 422.
func selfCeilingExceeded(wo workorder.WorkOrder) bool {
	return (wo.WorkClass == workorder.ClassFeature || wo.WorkClass == workorder.ClassRefactor) &&
		wo.AutonomyLevel.Rank() > workorder.A2.Rank()
}

// validateSelfOrder holds a direct request for the self repo to the profile the compiler
// emits (spec 49, ADR-0025): feature, refactor or bugfix at exactly A2, `make verify`, every
// forbidden path from wocompile.DefaultConfig and at most the class budget cap. It reads only
// the request and the compiled defaults, never runtime state.
func validateSelfOrder(wo workorder.WorkOrder) []string {
	cfg := wocompile.DefaultConfig()
	var p []string
	switch wo.WorkClass {
	case workorder.ClassFeature, workorder.ClassRefactor, workorder.ClassBugfix:
	default:
		p = append(p, fmt.Sprintf("work_class %q is not allowed for %s; use feature, refactor or bugfix", wo.WorkClass, cfg.Repo))
	}
	if wo.AutonomyLevel != workorder.A2 {
		p = append(p, fmt.Sprintf("autonomy_level must be exactly A2 for %s, got %q", cfg.Repo, wo.AutonomyLevel))
	}
	if wo.Plan.VerificationCommand != selfVerifyCommand {
		p = append(p, fmt.Sprintf("plan.verification_command must be exactly %q for %s", selfVerifyCommand, cfg.Repo))
	}
	for _, path := range slices.Concat(cfg.ForbiddenAlways, cfg.ForbiddenFirst) {
		if !slices.Contains(wo.Policy.ForbiddenPaths, path) {
			p = append(p, fmt.Sprintf("policy.forbidden_paths must include %q for %s", path, cfg.Repo))
		}
	}
	if limit, ok := cfg.BudgetUSD[wo.WorkClass]; ok && wo.Policy.Budget.MaxUSD > limit {
		p = append(p, fmt.Sprintf("policy.budget.max_usd %.2f is above the $%.2f cap for %s", wo.Policy.Budget.MaxUSD, limit, wo.WorkClass))
	}
	return p
}
