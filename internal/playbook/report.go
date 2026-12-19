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

var sensitiveReason = regexp.MustCompile(`(?i)gh[pousr]_|github_pat_|(AKIA|ASIA)[A-Z0-9]{16}|bearer\s|https?://|private key|password|secret|token\s*[:=]|api[_ -]?key|authorization|sk-[a-z0-9]{12}`)

func publicReason(reason string) string {
	// Never publish activity errors, which can contain arbitrary upstream data.
	for _, prefix := range []string{"checks failed to run", "auto-fix failed", "risk scoring failed", "landing failed", "unreadable (fail-closed)", "kill switch check failed", "self-hosting kill check failed"} {
		if before, _, ok := strings.Cut(reason, prefix+":"); ok {
			reason = before + prefix
			break
		}
	}
	if sensitiveReason.MatchString(reason) {
		return "details redacted"
	}
	reason = strings.Join(strings.Fields(reason), " ")
	if runes := []rune(reason); len(runes) > 500 {
		return string(runes[:500]) + "…"
	}
	return reason
}
