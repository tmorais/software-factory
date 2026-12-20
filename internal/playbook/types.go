// Package playbook holds the Temporal workflow that runs a Work Order through
// the factory loops: agent → PR loop (Auto-Fix) → risk → policy gate → land.
// It follows the dependency-upgrade request flow in docs/blueprint/platform/00-build-stack.md.
package playbook

import (
	"time"

	"github.com/tmorais/software-factory/internal/workorder"
)

const (
	// TaskQueue is the Temporal task queue factory workers poll.
	TaskQueue = "factory-playbooks"
	// SignalHumanDecision carries a HumanDecision for gated Work Orders.
	SignalHumanDecision = "human-decision"
	// QueryState returns the workflow's current State.
	QueryState = "state"
)

// Config tunes loop limits. Defaults come from DefaultConfig.
type Config struct {
	MaxAutoFixAttempts int           `json:"max_autofix_attempts"`
	HumanGateTimeout   time.Duration `json:"human_gate_timeout"`
}

// DefaultConfig is the W0/W1 baseline; calibrate against P11 baselines.
func DefaultConfig() Config {
	return Config{MaxAutoFixAttempts: 3, HumanGateTimeout: 72 * time.Hour}
}

// Input starts a playbook run.
type Input struct {
	WorkOrder workorder.WorkOrder `json:"work_order"`
	Config    Config              `json:"config"`
}

// AgentRequest asks an agent (Strands on AgentCore Runtime) to make the change.
type AgentRequest struct {
	SpentUSD  float64             `json:"spent_usd,omitempty"`
	WorkOrder workorder.WorkOrder `json:"work_order"`
	Shadow    bool                `json:"shadow"` // A0: push to a shadow branch, never open a PR
}

// AgentResult is what the agent produced and what it cost.
type AgentResult struct {
	Branch   string  `json:"branch"`
	HeadSHA  string  `json:"head_sha"`
	PRNumber int     `json:"pr_number,omitempty"`
	CostUSD  float64 `json:"cost_usd"`
	Summary  string  `json:"summary,omitempty"`
}

// ChecksResult is the CI verdict for one head SHA.
type ChecksResult struct {
	HeadSHA  string   `json:"head_sha"`
	Passed   bool     `json:"passed"`
	Failures []string `json:"failures,omitempty"` // check names only (kept small for audit attrs)
	Details  string   `json:"details,omitempty"`  // output tail for Auto-Fix (<= ~4 KB)
}

// AutoFixRequest asks the fixer agent to heal failing checks.
type AutoFixRequest struct {
	SpentUSD  float64             `json:"spent_usd,omitempty"`
	WorkOrder workorder.WorkOrder `json:"work_order"`
	Agent     AgentResult         `json:"agent"`
	Checks    ChecksResult        `json:"checks"`
	Attempt   int                 `json:"attempt"`
}

// RiskRequest asks the risk service to score the exact SHA.
type RiskRequest struct {
	WorkOrder workorder.WorkOrder `json:"work_order"`
	HeadSHA   string              `json:"head_sha"`
}

// RiskResult is the assessed risk and why.
type RiskResult struct {
	Level   workorder.RiskLevel `json:"level"`
	Score   float64             `json:"score"`
	Reasons []string            `json:"reasons,omitempty"`
	// Facts are the structured diff facts behind Reasons, for the policy gate (zero when the scorer
	// does not look at a real diff, e.g. the fake).
	Facts DiffFacts `json:"facts"`
}

// DiffFacts is what the policy gate needs to know about the change beyond the risk level.
type DiffFacts struct {
	ForbiddenHits       []string `json:"forbidden_hits,omitempty"`       // changed paths matching forbidden_paths
	TestsWeakened       int      `json:"tests_weakened,omitempty"`       // deleted/shrunk tests, removed tests, skip markers
	VerificationChanged bool     `json:"verification_changed,omitempty"` // CI / verification definitions touched
}

// GateOutcome is the policy gate's verdict.
type GateOutcome string

const (
	GateAllowLand    GateOutcome = "allow-land"    // green lane: land without a human
	GateRequireHuman GateOutcome = "require-human" // wait for a human decision
	GateDeny         GateOutcome = "deny"          // nobody may land this commit
)

// GateRequest asks the policy gate to decide on the exact SHA, with the risk assessment.
type GateRequest struct {
	WorkOrder workorder.WorkOrder `json:"work_order"`
	HeadSHA   string              `json:"head_sha"`
	Risk      RiskResult          `json:"risk"`
}

// GateDecision is the verdict plus the evidence for it (P09): the determining policy IDs and the
// version (content hash) of the policy set that decided.
type GateDecision struct {
	Outcome       GateOutcome `json:"outcome"`
	Engine        string      `json:"engine"`
	PolicyIDs     []string    `json:"policy_ids,omitempty"`
	PolicyVersion string      `json:"policy_version,omitempty"`
	Reason        string      `json:"reason,omitempty"`
}

// LandRequest enqueues the PR in the merge queue at a pinned SHA.
type LandRequest struct {
	Decision  *DecisionEvidence   `json:"decision,omitempty"`
	WorkOrder workorder.WorkOrder `json:"work_order"`
	PRNumber  int                 `json:"pr_number"`
	HeadSHA   string              `json:"head_sha"`
	Approver  string              `json:"approver"` // "policy" or a human id
}

// LandResult reports the merge commit.
type LandResult struct {
	MergeSHA string `json:"merge_sha"`
	// Queue metrics (ADR-0004); zero from the fake lander. The workflow records them as a
	// land.completed audit event; OTel instruments arrive with step 11.
	SlotWaitMS    int64  `json:"slot_wait_ms,omitempty"`   // time waiting for the per-repo slot
	LandMS        int64  `json:"land_ms,omitempty"`        // total time inside Land, wait included
	BranchUpdated bool   `json:"branch_updated,omitempty"` // base was merged into the PR branch
	Rebases       int    `json:"rebases,omitempty"`        // extra update rounds after the first
	LandedSHA     string `json:"landed_sha,omitempty"`     // the PR head that was squash-merged
}

// AuditEvent is one evidence record keyed by Work Order and SHA (P09).
type AuditEvent struct {
	WorkOrderID string            `json:"work_order_id"`
	Type        string            `json:"type"`
	SHA         string            `json:"sha,omitempty"`
	At          time.Time         `json:"at"`
	Attrs       map[string]string `json:"attrs,omitempty"`
}

// StatusUpdate mirrors workflow progress to the Work Order store.
type StatusUpdate struct {
	WorkOrderID string           `json:"work_order_id"`
	Status      workorder.Status `json:"status"`
	RunID       string           `json:"run_id,omitempty"`
}

// HumanDecision is sent on SignalHumanDecision.
type HumanDecision struct {
	HeadSHA  string `json:"head_sha,omitempty"`
	ProofRef string `json:"proof_ref,omitempty"`
	Approve  bool   `json:"approve"`
	By       string `json:"by"`
	Reason   string `json:"reason,omitempty"`
}

// State is what QueryState returns and what the workflow ends with.
type State struct {
	Decision  *DecisionEvidence   `json:"decision,omitempty"`
	Status    workorder.Status    `json:"status"`
	Reason    string              `json:"reason,omitempty"`
	SpentUSD  float64             `json:"spent_usd"`
	AutoFixes int                 `json:"autofixes"`
	Branch    string              `json:"branch,omitempty"`
	PRNumber  int                 `json:"pr_number,omitempty"`
	HeadSHA   string              `json:"head_sha,omitempty"`
	Risk      workorder.RiskLevel `json:"risk,omitempty"`
	Approver  string              `json:"approver,omitempty"`
	MergeSHA  string              `json:"merge_sha,omitempty"`
}
