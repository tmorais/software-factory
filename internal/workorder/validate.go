package workorder

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	idPattern        = regexp.MustCompile(`^wo-\d{4}-\d{6}$`)
	repoPattern      = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	principalPattern = regexp.MustCompile(`^agent://factory/[a-z0-9-]+@[a-z0-9-]+$`)
)

// ValidID reports whether id has the Work Order ID format.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// ValidationError lists every rule a Work Order breaks, so callers fix all at once.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string {
	return "invalid work order: " + strings.Join(e.Problems, "; ")
}

// IsValidationError reports whether err is a *ValidationError.
func IsValidationError(err error) bool {
	var ve *ValidationError
	return errors.As(err, &ve)
}

// Validate checks structure and charter rules. It never mutates wo.
func Validate(wo WorkOrder) error {
	var p []string
	add := func(format string, args ...any) { p = append(p, fmt.Sprintf(format, args...)) }

	if wo.SchemaVersion != SchemaVersion {
		add("schema_version must be %q, got %q", SchemaVersion, wo.SchemaVersion)
	}
	if !idPattern.MatchString(wo.ID) {
		add("id must match wo-YYYY-NNNNNN, got %q", wo.ID)
	}
	if wo.Tenant.Org == "" || wo.Tenant.Team == "" || wo.Tenant.Project == "" {
		add("tenant.org, tenant.team and tenant.project are required")
	}
	if !repoPattern.MatchString(wo.Target.Repo) {
		add("target.repo must be owner/name, got %q", wo.Target.Repo)
	}
	if wo.Target.BaseBranch == "" {
		add("target.base_branch is required")
	}

	ceiling, knownClass := MaxAutonomy[wo.WorkClass]
	if !knownClass {
		add("work_class %q is not supported", wo.WorkClass)
	}
	if wo.AutonomyLevel.Rank() < 0 {
		add("autonomy_level must be A0..A4, got %q", wo.AutonomyLevel)
	} else if knownClass && wo.AutonomyLevel.Rank() > ceiling.Rank() {
		add("autonomy_level %s exceeds the charter ceiling %s for %s", wo.AutonomyLevel, ceiling, wo.WorkClass)
	}
	if knownClass && RequiresIntent(wo.WorkClass) {
		if wo.IntentRef == "" {
			add("intent_ref is required for %s (AI-DLC plan contract, ADR-0001)", wo.WorkClass)
		}
		if len(wo.Plan.Units) == 0 {
			add("plan.units is required for %s", wo.WorkClass)
		}
	}
	if wo.IntentRef != "" && !strings.HasPrefix(wo.IntentRef, "aidlc/spaces/") {
		add("intent_ref must point under aidlc/spaces/, got %q", wo.IntentRef)
	}
	if strings.TrimSpace(wo.Plan.VerificationCommand) == "" {
		add("plan.verification_command is required")
	}

	if wo.Policy.RiskCeiling.Rank() < 0 {
		add("policy.risk_ceiling must be low, medium or high, got %q", wo.Policy.RiskCeiling)
	}
	if wo.Policy.Budget.MaxUSD <= 0 {
		add("policy.budget.max_usd must be > 0")
	}
	for _, fp := range wo.Policy.ForbiddenPaths {
		if strings.TrimSpace(fp) == "" {
			add("policy.forbidden_paths must not contain empty entries")
			break
		}
	}

	switch wo.Provenance.RequestedBy {
	case SourceHuman, SourceSignal:
	default:
		add("provenance.requested_by must be human or signal, got %q", wo.Provenance.RequestedBy)
	}
	if !principalPattern.MatchString(wo.Provenance.Principal) {
		add("provenance.principal must look like agent://factory/<agent>@<tenant>, got %q", wo.Provenance.Principal)
	}

	if len(p) > 0 {
		return &ValidationError{Problems: p}
	}
	return nil
}
