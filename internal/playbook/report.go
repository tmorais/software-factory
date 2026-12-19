package playbook

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/tmorais/software-factory/internal/workorder"
)

type TerminalReport struct {
	Repo, RunID, Reason string
	PRNumber            int
	Status              workorder.Status
}

// TerminalReporter is optional so fake agents never contact GitHub.
type TerminalReporter interface {
	ReportTerminal(context.Context, TerminalReport) error
}

func (a *Activities) ReportTerminal(ctx context.Context, report TerminalReport) error {
	if reporter, ok := a.P.Agent.(TerminalReporter); ok {
		if reporter.ReportTerminal(ctx, report) != nil {
			// GitHub errors may include the response body.
			return errors.New("terminal PR comment delivery failed")
		}
	}
	return nil
}

// Only a workflow-generated outer label can delimit an activity error.
// Nested diagnostics and labels quoted by reviewers have no authority.
var diagnosticPrefix = regexp.MustCompile(`^(checks failed to run|agent failed|auto-fix failed|risk scoring failed|landing failed|halted before (agent|auto-fix|autofix-[0-9]+|land): (kill switch check failed|self-hosting kill check failed|flag [a-zA-Z0-9_.-]+ unreadable \(fail-closed\))):`)

var sensitiveReason = regexp.MustCompile(`(?i)gh[pousr]_|github_pat_|(AKIA|ASIA)[A-Z0-9]{16}|\bbearer +[^ ]+|\bbasic +[a-z0-9+/]{8,}={0,2}\b|https?://|[a-z][a-z0-9+.-]*://[^ /?#]+@|private key|password|secret|token *[:=]|api[_ -]?key|authorization|sk-[a-z0-9]{12}`)

func publicReason(reason string) string {
	if prefix := diagnosticPrefix.FindString(reason); prefix != "" {
		return strings.TrimSuffix(prefix, ":")
	}
	// Screen the complete normalized text before truncating for display.
	reason = strings.Join(strings.Fields(reason), " ")
	if sensitiveReason.MatchString(reason) {
		return "details redacted"
	}
	if runes := []rune(reason); len(runes) > 500 {
		return string(runes[:500]) + "…"
	}
	return reason
}
