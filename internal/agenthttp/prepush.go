package agenthttp

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/risk/rules"
	"github.com/tmorais/software-factory/internal/workorder"
)

// Pre-push check (P08, spec 65). Before an attempt is committed and pushed, the staged diff is
// checked for forbidden_paths and secrets. A hit fails the attempt non-retryably: the branch is
// never pushed. The risk scorer and the Cedar gate re-check the diff at landing (defence in depth).
//
// Findings carry a path, a line number and a rule name. The matched text is never returned,
// logged or audited.

const (
	// DefaultMaxPaths and DefaultMaxAddedLines bound the check. Above them it refuses (fail closed).
	DefaultMaxPaths      = 2000
	DefaultMaxAddedLines = 50000
	maxLineScan          = 64 << 10 // bytes scanned per added line
	maxListed            = 20       // findings listed in the reason

	// ErrTypePrePush is the Temporal application error type of a refusal.
	ErrTypePrePush = "PrePushRefused"
	// AuditPushRefused is the audit event type of a refusal.
	AuditPushRefused = "agent.push-refused"
)

// secretRule mirrors a credential-shaped rule of scripts/sanitize_proof.py (RESIDUE and RULES).
// Keep the two lists in step: the parity is documented in docs/specs/65-prepush-check.md.
type secretRule struct {
	name string
	re   *regexp.Regexp
}

var secretRules = []secretRule{
	{"github-token", regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`)},
	{"github-pat", regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`)},
	{"anthropic-key", regexp.MustCompile(`sk-ant-`)},
	{"api-key", regexp.MustCompile(`(?:^|[^A-Za-z0-9])sk-[A-Za-z0-9_-]{20,}`)},
	{"aws-access-key", regexp.MustCompile(`AKIA[0-9A-Z]{16}`)},
	{"private-key", regexp.MustCompile(`BEGIN [A-Z ]*PRIVATE KEY`)},
	{"dsn-credentials", regexp.MustCompile(`\b[a-z][a-z0-9+.-]*://[^\s/@:]+:[^\s/@]+@`)},
}

// prePush is the check. Zero caps mean the defaults.
type prePush struct {
	forbidden     []string
	maxPaths      int
	maxAddedLines int
}

func (c prePush) caps() (int, int) {
	p, l := c.maxPaths, c.maxAddedLines
	if p <= 0 {
		p = DefaultMaxPaths
	}
	if l <= 0 {
		l = DefaultMaxAddedLines
	}
	return p, l
}

// refusal is a failed check: a kind for the audit event and findings for the reason.
type refusal struct {
	kind     string // forbidden-path, secret, too-large
	findings []string
}

func (r refusal) error() error {
	list := r.findings
	extra := ""
	if len(list) > maxListed {
		extra = fmt.Sprintf("; and %d more", len(list)-maxListed)
		list = list[:maxListed]
	}
	return forge.NonRetryable(ErrTypePrePush, fmt.Errorf("pre-push check refused the change (%s): %s%s", r.kind, strings.Join(list, "; "), extra))
}

// check inspects the staged diff in g. It returns a refusal, or an error for a git failure.
func (c prePush) check(ctx context.Context, g forge.Git) (*refusal, error) {
	maxPaths, maxLines := c.caps()

	// 1. Paths, bounded. --no-renames lists both sides of a rename (as delete + add); deletions are listed.
	out, err := g.Run(ctx, "-c", "core.quotepath=off", "diff", "--cached", "--numstat", "--no-renames", "-z")
	if err != nil {
		return nil, err
	}
	var paths []string
	added := 0
	for _, rec := range strings.Split(out, "\x00") {
		if strings.TrimSpace(rec) == "" {
			continue
		}
		f := strings.SplitN(rec, "\t", 3)
		if len(f) != 3 {
			continue
		}
		paths = append(paths, f[2])
		if n, err := strconv.Atoi(f[0]); err == nil { // "-" for binary: not content-scanned
			added += n
		}
	}
	if len(paths) > maxPaths || added > maxLines {
		return &refusal{kind: "too-large", findings: []string{
			fmt.Sprintf("diff too large to scan: %d files / %d added lines (caps %d / %d)", len(paths), added, maxPaths, maxLines)}}, nil
	}

	// 2. Forbidden paths.
	sort.Strings(paths)
	var hits []string
	for _, p := range paths {
		// A secret in the path must never become part of an audit finding.
		for _, rule := range secretRules {
			if rule.re.MatchString(p) {
				return &refusal{kind: "secret", findings: []string{"secret pattern " + rule.name + " in staged path"}}, nil
			}
		}
		if pat, ok := rules.MatchForbidden(c.forbidden, p); ok {
			hits = append(hits, fmt.Sprintf("forbidden path: %s matches %s", p, pat))
		}
	}
	if len(hits) > 0 {
		return &refusal{kind: "forbidden-path", findings: hits}, nil
	}

	// 3. Secrets, on added lines only.
	if added == 0 {
		return nil, nil
	}
	diff, err := g.Run(ctx, "-c", "core.quotepath=off", "diff", "--cached", "-U0", "--no-renames", "--no-color", "--no-ext-diff", "--no-textconv")
	if err != nil {
		return nil, err
	}
	if hits := scanDiff(diff); len(hits) > 0 {
		return &refusal{kind: "secret", findings: hits}, nil
	}
	return nil, nil
}

var hunkRe = regexp.MustCompile(`^@@ -\S+ \+(\d+)(?:,\d+)? @@`)

// scanDiff walks a -U0 unified diff and reports "secret pattern <rule> at <path>:<line>" for each
// added line that matches a rule. It never returns line content.
func scanDiff(diff string) []string {
	var hits []string
	path, line := "", 0
	for _, l := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			path = ""
		case path == "" && strings.HasPrefix(l, "+++ "):
			path = diffPath(strings.TrimPrefix(l, "+++ "))
		case strings.HasPrefix(l, "@@"):
			if m := hunkRe.FindStringSubmatch(l); m != nil {
				line, _ = strconv.Atoi(m[1])
			}
		case strings.HasPrefix(l, "+") && path != "":
			text := l[1:]
			if len(text) > maxLineScan {
				text = text[:maxLineScan]
			}
			for _, r := range secretRules {
				if r.re.MatchString(text) {
					hits = append(hits, fmt.Sprintf("secret pattern %s at %s:%d", r.name, path, line))
				}
			}
			line++
		}
	}
	return hits
}

// diffPath turns the target of a "+++ " header into a repo path ("" for /dev/null).
func diffPath(s string) string {
	if s == "/dev/null" {
		return ""
	}
	if strings.HasPrefix(s, `"`) {
		if u, err := strconv.Unquote(s); err == nil {
			s = u
		}
	}
	return strings.TrimPrefix(s, "b/")
}

// refuse audits and returns the refusal as a non-retryable error. A failing sink never hides it.
func (r *Runner) refuse(ctx context.Context, wo workorder.WorkOrder, branch string, ref *refusal) error {
	r.log().WarnContext(ctx, "pre-push check refused the change", "work_order", wo.ID, "branch", branch, "kind", ref.kind, "findings", len(ref.findings))
	if r.Audit != nil {
		ev := playbook.AuditEvent{
			WorkOrderID: wo.ID, Type: AuditPushRefused, At: time.Now().UTC(),
			Attrs: map[string]string{"branch": branch, "kind": ref.kind, "findings": strings.Join(ref.findings, "; ")},
		}
		if err := r.Audit.Emit(ctx, ev); err != nil {
			r.log().ErrorContext(ctx, "audit emit failed for push refusal", "work_order", wo.ID, "error", err.Error())
		}
	}
	return ref.error()
}
