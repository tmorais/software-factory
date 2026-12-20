package playbook

import (
	"bytes"
	"encoding/base64"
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

var decisionHead = regexp.MustCompile("^[0-9a-f]{40}$")
var decisionProof = regexp.MustCompile("^[0-9a-f]{64}$")

// ValidBinding checks the wire format shared by HTTP, signals and landing.
func (d HumanDecision) ValidBinding(requireProof bool) bool {
	return decisionHead.MatchString(d.HeadSHA) && ((!requireProof && d.ProofRef == "") || decisionProof.MatchString(d.ProofRef))
}

// Approves binds the recorded reviewer and proof to exactly one commit.
func (d *DecisionEvidence) Approves(head, by string) bool {
	return d != nil && d.Approve && strings.TrimSpace(by) != "" && d.By == by && d.HeadSHA == head &&
		decisionHead.MatchString(head) && decisionProof.MatchString(d.ProofRef)
}

// Match the credential families screened before push and terminal reporting.
// Also screen unlabeled hex bearer credentials used by local decision clients.
var decisionCredential = regexp.MustCompile(`(?i)gh[pousr]_|github_pat_|(AKIA|ASIA)[A-Z0-9]{16}|bearer\s|://|private key|password|secret|token\s*[:=]|api[_ -]?key|authorization|sk-ant-|sk-[a-z0-9_-]{12}|[a-f0-9]{64}`)

// Match standalone Basic values after whitespace normalization. Check the
// decoded user:password separator so ordinary prose stays readable.
var basicValue = regexp.MustCompile(`(?i)\bbasic ([a-z0-9+/]+)`)

func containsBasicCredential(reason string) bool {
	for _, match := range basicValue.FindAllStringSubmatch(reason, -1) {
		decoded, err := base64.RawStdEncoding.DecodeString(match[1])
		if err == nil && bytes.ContainsRune(decoded, ':') {
			return true
		}
	}
	return false
}

// redactedReason replaces credential-bearing rejection text. It is the whole
// public reason, with no "rejected by" prefix (#152 contract).
const redactedReason = "details redacted"

// ForSignal removes unused or unsafe text before Temporal persists the signal.
// Apply it again in the workflow for signals from older clients.
func (d HumanDecision) ForSignal() HumanDecision {
	if d.Approve {
		d.Reason = ""
	} else {
		d.Reason = strings.Join(strings.Fields(d.Reason), " ")
		if decisionCredential.MatchString(d.Reason) || containsBasicCredential(d.Reason) {
			d.Reason = redactedReason
		} else if r := []rune(d.Reason); len(r) > 500 {
			d.Reason = string(r[:499]) + "…"
		}
	}
	return d
}
