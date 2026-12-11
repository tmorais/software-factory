package workorder

// MaxAutonomy is the ceiling each work class may reach under the P15 charter.
// Classes that need planning keep AI-DLC human gates (ADR-0003), so they stop
// at A2. Promotions inside a ceiling are decided per class × repo by the
// charter, not by the Work Order author.
var MaxAutonomy = map[WorkClass]AutonomyLevel{
	ClassDependencyUpgrade: A4,
	ClassCVEPatch:          A4,
	ClassFlakyTest:         A4,
	ClassMigration:         A4,
	ClassBugfix:            A3,
	ClassFeature:           A2,
	ClassRefactor:          A2,
}

// RequiresIntent reports whether a class must carry an approved AI-DLC record.
// Playbook classes (A3+ capable) run without one (ADR-0003).
func RequiresIntent(c WorkClass) bool {
	return c == ClassFeature || c == ClassRefactor
}

// GreenLaneEligible reports whether the policy gate may land without a human:
// autonomy A3+ and assessed risk within the Work Order's ceiling and at most low.
// This is the in-process stand-in for the Cedar evaluator (P09).
func GreenLaneEligible(level AutonomyLevel, assessed, ceiling RiskLevel) bool {
	if level.Rank() < A3.Rank() {
		return false
	}
	if assessed.Rank() < 0 || ceiling.Rank() < 0 {
		return false
	}
	return assessed.Rank() <= ceiling.Rank() && assessed == RiskLow
}
