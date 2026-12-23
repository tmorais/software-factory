// Package intake is the private feedback inbox with an owner gate (spec 278, ADR-0028): signals are
// grouped into candidates, only the owner decides, and only owner-approved text is published.
package intake

import (
	"errors"
	"time"

	"github.com/tmorais/software-factory/internal/playbook"
)

// Bounds (spec 278, non-functional).
const (
	MaxText      = 100 << 10
	MaxNewPerDay = 50
	MaxLimit     = 200
	DefaultLimit = 50
	// PurgeAfter is how long raw text is kept after a candidate closes.
	PurgeAfter = 90 * 24 * time.Hour

	maxIssueBody = 65000 // GitHub refuses bodies over 65536 characters; the marker needs room
	maxName      = 256
	maxURL       = 2048
	maxReason    = 2000
)

// State of a candidate.
type State string

// States.
const (
	StateNew       State = "new"
	StateNeedsInfo State = "needs-info"
	StateApproved  State = "approved"
	StatePromoted  State = "promoted"
	StateDeclined  State = "declined"
	StateSnoozed   State = "snoozed"
	StateDuplicate State = "duplicate"
)

// States lists every state, for request validation.
var States = []State{StateNew, StateNeedsInfo, StateApproved, StatePromoted, StateDeclined, StateSnoozed, StateDuplicate}

// open reports whether the owner may still decide on a candidate in this state.
func (s State) open() bool { return s == StateNew || s == StateNeedsInfo || s == StateSnoozed }

// Decision actions.
const (
	ActionApprove   = "approve"
	ActionDecline   = "decline"
	ActionNeedsInfo = "needs-info"
	ActionSnooze    = "snooze"
	ActionDuplicate = "duplicate"
)

// SourceManual is the only source in this slice.
const SourceManual = "manual"

var (
	// ErrNotFound: unknown candidate or key.
	ErrNotFound = errors.New("candidate not found")
	// ErrConflict: a conditional write lost; re-read and retry.
	ErrConflict = errors.New("write conflict")
	// ErrStale: the decision names an old revision.
	ErrStale = errors.New("stale revision")
	// ErrState: the state does not allow the action.
	ErrState = errors.New("the candidate state does not allow this action")
	// ErrPrivate: a private candidate is never published.
	ErrPrivate = errors.New("a private candidate cannot be published")
	// ErrTooLarge: text over MaxText.
	ErrTooLarge = errors.New("text is over 100 KB")
	// ErrCap: the daily cap of new candidates per source.
	ErrCap = errors.New("daily cap of new candidates reached")
)

// InvalidError is a malformed request. The message never repeats submitted text.
type InvalidError string

func (e InvalidError) Error() string { return string(e) }

// RejectedError refuses content or a target. Rule names the check, never the match; At, when set, names a
// code point and where it is.
type RejectedError struct{ Rule, At string }

func (e RejectedError) Error() string {
	if e.At == "" {
		return "rejected by rule " + e.Rule
	}
	return "rejected by rule " + e.Rule + ": " + e.At
}

// Signal is one piece of feedback.
type Signal struct {
	Source     string `json:"source"`
	ExternalID string `json:"external_id"`
	TargetRepo string `json:"target_repo"`
	Title      string `json:"title"`
	Text       string `json:"text"`
	GroupKey   string `json:"group_key,omitempty"`
	URL        string `json:"url,omitempty"`
	Private    bool   `json:"private,omitempty"`
}

// Evidence is a stored signal. Title, Text and URL are removed by the purge.
type Evidence struct {
	Source     string    `json:"source"`
	ExternalID string    `json:"external_id"`
	Title      string    `json:"title,omitempty"`
	Text       string    `json:"text,omitempty"`
	URL        string    `json:"url,omitempty"`
	At         time.Time `json:"at"`
}

// Approval is the exact text the owner approved.
type Approval struct {
	Title      string    `json:"title,omitempty"`
	Body       string    `json:"body,omitempty"`
	WorkClass  string    `json:"work_class"`
	TargetRepo string    `json:"target_repo"`
	SHA256     string    `json:"sha256"`
	At         time.Time `json:"at"`
}

// Candidate groups signals about one problem. Revision rises with new evidence and decisions.
type Candidate struct {
	ID          string     `json:"id"`
	Revision    int        `json:"revision"`
	State       State      `json:"state"`
	Source      string     `json:"source"`
	TargetRepo  string     `json:"target_repo"`
	Fingerprint string     `json:"fingerprint,omitempty"`
	Title       string     `json:"title,omitempty"`
	Private     bool       `json:"private,omitempty"`
	Signals     int        `json:"signals"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	ClosedAt    *time.Time `json:"closed_at,omitempty"`
	Until       *time.Time `json:"until,omitempty"`
	Reason      string     `json:"reason,omitempty"`
	DuplicateOf string     `json:"duplicate_of,omitempty"`
	Merged      []string   `json:"merged,omitempty"` // duplicates whose evidence is shown here
	Approval    *Approval  `json:"approval,omitempty"`
	Issue       int        `json:"issue,omitempty"`
	Purged      bool       `json:"purged,omitempty"`
}

// record is the stored candidate: what the API shows plus delivery state.
type record struct {
	Candidate
	// Pending holds audit events the sink has not accepted yet; they are written with the change
	// they describe and nothing is published while one is unsent.
	Pending   []playbook.AuditEvent `json:"pending,omitempty"`
	LeaseID   string                `json:"lease_id,omitempty"`
	LeaseTo   time.Time             `json:"lease_to,omitzero"`
	NotBefore time.Time             `json:"not_before,omitzero"`
	Attempted time.Time             `json:"attempted,omitzero"` // set before a create whose outcome is unknown
	PurgeDone bool                  `json:"purge_done,omitempty"`

	version int64
}

// Decision is the owner's request about one candidate.
type Decision struct {
	Action     string `json:"action"`
	Revision   int    `json:"revision"`
	Title      string `json:"title,omitempty"`
	Body       string `json:"body,omitempty"`
	WorkClass  string `json:"work_class,omitempty"`
	TargetRepo string `json:"target_repo,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Until      string `json:"until,omitempty"`
	Of         string `json:"of,omitempty"`
}
