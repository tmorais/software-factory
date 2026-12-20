// Package workorder defines the Work Order: the versioned contract between the
// AI-DLC plan layer and the factory control plane (ADR-0001).
package workorder

import "time"

// SchemaVersion is the Work Order contract version. Bump on any breaking change
// and keep contracts/workorder/<version>/workorder.schema.json in sync.
const SchemaVersion = "v0"

// WorkClass is the kind of change a Work Order asks for.
type WorkClass string

const (
	ClassFeature           WorkClass = "feature"
	ClassBugfix            WorkClass = "bugfix"
	ClassDependencyUpgrade WorkClass = "dependency-upgrade"
	ClassCVEPatch          WorkClass = "cve-patch"
	ClassMigration         WorkClass = "migration"
	ClassFlakyTest         WorkClass = "flaky-test"
	ClassRefactor          WorkClass = "refactor"
)

// AutonomyLevel is the P15 charter level, A0 (shadow) to A4 (lights-out).
type AutonomyLevel string

const (
	A0 AutonomyLevel = "A0" // Shadow: PR on shadow branch, never opened.
	A1 AutonomyLevel = "A1" // Suggest: opens PR, human reviews and lands.
	A2 AutonomyLevel = "A2" // Supervised: self-heals CI, human approves.
	A3 AutonomyLevel = "A3" // Green lane: lands via policy gate.
	A4 AutonomyLevel = "A4" // Lights-out: signal to verified deploy.
)

// Rank returns 0..4 for a valid level, -1 otherwise.
func (a AutonomyLevel) Rank() int {
	switch a {
	case A0:
		return 0
	case A1:
		return 1
	case A2:
		return 2
	case A3:
		return 3
	case A4:
		return 4
	}
	return -1
}

// RiskLevel is the risk ceiling a Work Order may land at.
type RiskLevel string

const (
	RiskLow    RiskLevel = "low"
	RiskMedium RiskLevel = "medium"
	RiskHigh   RiskLevel = "high"
)

// Rank returns 0..2 for a valid level, -1 otherwise.
func (r RiskLevel) Rank() int {
	switch r {
	case RiskLow:
		return 0
	case RiskMedium:
		return 1
	case RiskHigh:
		return 2
	}
	return -1
}

// RequestSource says whether a human or a signal (CVE feed, flaky detector) asked.
type RequestSource string

const (
	SourceHuman  RequestSource = "human"
	SourceSignal RequestSource = "signal"
)

// Status is the lifecycle state the control plane reports for a Work Order.
type Status string

const (
	StatusAccepted        Status = "accepted"
	StatusRunning         Status = "running"
	StatusAwaitingHuman   Status = "awaiting-human"
	StatusLanded          Status = "landed"
	StatusHalted          Status = "halted" // kill switch or budget stop
	StatusFailed          Status = "failed"
	StatusRejected        Status = "rejected"
	StatusShadowCompleted Status = "shadow-completed"
)

// Advance returns the status a SetStatus from cur to next must store. A terminal status is final,
// and accepted is the initial status: a late or stale update never reopens or regresses a Work
// Order, so a slot released by a terminal status cannot be taken back (ADR-0025).
func (cur Status) Advance(next Status) Status {
	if cur.Terminal() || (next == StatusAccepted && cur != StatusAccepted) {
		return cur
	}
	return next
}

// Terminal reports whether no further transition is expected from s.
func (s Status) Terminal() bool {
	switch s {
	case StatusLanded, StatusHalted, StatusFailed, StatusRejected, StatusShadowCompleted:
		return true
	}
	return false
}

// Tenant locates the work in the org → team → project chain.
type Tenant struct {
	Org     string `json:"org"`
	Team    string `json:"team"`
	Project string `json:"project"`
}

// Plan carries the approved AI-DLC output the agent must execute.
type Plan struct {
	Units               []string `json:"units,omitempty"`
	Contracts           []string `json:"contracts,omitempty"`
	VerificationCommand string   `json:"verification_command"`
}

// Budget caps spend for the whole Work Order (P12).
type Budget struct {
	Tier   string  `json:"tier,omitempty"`
	MaxUSD float64 `json:"max_usd"`
}

// Policy bounds what the agent may touch and how risky a landing may be.
type Policy struct {
	RiskCeiling    RiskLevel `json:"risk_ceiling"`
	ForbiddenPaths []string  `json:"forbidden_paths,omitempty"`
	Budget         Budget    `json:"budget"`
}

// Evidence links the Work Order to audit shards (AI-DLC audit + factory events).
type Evidence struct {
	AuditShards []string `json:"audit_shards,omitempty"`
}

// Provenance records who asked and which agent principal acts (P08).
type Provenance struct {
	RequestedBy RequestSource `json:"requested_by"`
	Principal   string        `json:"principal"`
}

// Target is the repository and base the change applies to.
type Target struct {
	Repo       string `json:"repo"`        // owner/name
	BaseBranch string `json:"base_branch"` // usually main
}

// WorkOrder is the unit of work the factory schedules, budgets and audits.
type WorkOrder struct {
	SchemaVersion string        `json:"schema_version"`
	ID            string        `json:"id"`
	Tenant        Tenant        `json:"tenant"`
	Target        Target        `json:"target"`
	WorkClass     WorkClass     `json:"work_class"`
	AutonomyLevel AutonomyLevel `json:"autonomy_level"`
	IntentRef     string        `json:"intent_ref,omitempty"`
	Plan          Plan          `json:"plan"`
	Policy        Policy        `json:"policy"`
	Evidence      Evidence      `json:"evidence"`
	Provenance    Provenance    `json:"provenance"`
	CreatedAt     time.Time     `json:"created_at"`
}
