// Package secretscan holds the credential-shaped patterns shared by the pre-push check (spec 65) and
// the intake publisher (spec 278). Callers report the rule name, never the matched text.
package secretscan

import "regexp"

// Rule mirrors a credential-shaped rule of scripts/sanitize_proof.py (RESIDUE and RULES).
// Keep the two lists in step: the parity is documented in docs/specs/65-prepush-check.md.
type Rule struct {
	Name string
	Re   *regexp.Regexp
}

// Rules is the shared list.
var Rules = []Rule{
	{"github-token", regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`)},
	{"github-pat", regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`)},
	{"anthropic-key", regexp.MustCompile(`sk-ant-`)},
	{"api-key", regexp.MustCompile(`(?:^|[^A-Za-z0-9])sk-[A-Za-z0-9_-]{20,}`)},
	{"aws-access-key", regexp.MustCompile(`AKIA[0-9A-Z]{16}`)},
	{"private-key", regexp.MustCompile(`BEGIN [A-Z ]*PRIVATE KEY`)},
	{"dsn-credentials", regexp.MustCompile(`\b[a-z][a-z0-9+.-]*://[^\s/@:]+:[^\s/@]+@`)},
}

// Match returns the name of the first rule that matches s, or "".
func Match(s string) string {
	for _, r := range Rules {
		if r.Re.MatchString(s) {
			return r.Name
		}
	}
	return ""
}
