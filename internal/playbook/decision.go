package playbook

import (
	"regexp"
	"strings"
)

// DecisionEvidence excludes free text from the durable decision and Console.
type DecisionEvidence struct {
	HeadSHA  string `json:"head_sha"`
	ProofRef string `json:"proof_ref,omitempty"`
	Approve  bool   `json:"approve"`
	By       string `json:"by"`
}

// Match the credential families screened before push and terminal reporting.
// Also screen unlabeled hex bearer credentials used by local decision clients.
var decisionCredential = regexp.MustCompile(`(?i)gh[pousr]_|github_pat_|(AKIA|ASIA)[A-Z0-9]{16}|bearer\s|://|private key|password|secret|token\s*[:=]|api[_ -]?key|authorization|sk-ant-|sk-[a-z0-9_-]{12}|[a-f0-9]{64}`)

// ForSignal removes unused or unsafe text before Temporal persists the signal.
// Apply it again in the workflow for signals from older clients.
func (d HumanDecision) ForSignal() HumanDecision {
	if d.Approve {
		d.Reason = ""
	} else {
		d.Reason = strings.Join(strings.Fields(d.Reason), " ")
		if decisionCredential.MatchString(d.Reason) {
			d.Reason = "details redacted"
		} else if r := []rune(d.Reason); len(r) > 500 {
			d.Reason = string(r[:499]) + "…"
		}
	}
	return d
}
