package playbook

import (
	"errors"

	"go.temporal.io/sdk/temporal"
)

// AttemptFailedType is the Temporal application error type for a failed agent attempt whose
// adapter had no more specific type (spec 66, P12: failed attempts spend tokens too).
const AttemptFailedType = "AgentAttemptFailed"

// AttemptCost is what a failed agent attempt spent. It travels as the details of the activity's
// error so the workflow can charge it (invariant 4). Known is false when the adapter cannot tell
// (crash, timeout, transport error): the workflow then charges a conservative estimate.
type AttemptCost struct {
	CostUSD float64 `json:"cost_usd"`
	Known   bool    `json:"known"`
}

// WithAttemptCost attaches the spend of a failed attempt to err. The error type and the
// non-retryable flag of an existing Temporal application error are preserved, so callers
// that classify failures keep working. A nil err stays nil.
func WithAttemptCost(err error, costUSD float64, known bool) error {
	if err == nil {
		return nil
	}
	typ, nonRetryable := AttemptFailedType, false
	var ae *temporal.ApplicationError
	if errors.As(err, &ae) {
		typ, nonRetryable = ae.Type(), ae.NonRetryable()
	}
	return temporal.NewApplicationErrorWithOptions(err.Error(), typ, temporal.ApplicationErrorOptions{
		NonRetryable: nonRetryable,
		Cause:        err,
		Details:      []any{AttemptCost{CostUSD: costUSD, Known: known}},
	})
}

// attemptCostOf reads the spend carried by an activity error. Known is false when none was attached.
func attemptCostOf(err error) (c AttemptCost, nonRetryable bool) {
	var ae *temporal.ApplicationError
	if !errors.As(err, &ae) {
		return AttemptCost{}, false
	}
	nonRetryable = ae.NonRetryable()
	if ae.HasDetails() {
		var d AttemptCost
		if ae.Details(&d) == nil {
			return d, nonRetryable
		}
	}
	return AttemptCost{}, nonRetryable
}
