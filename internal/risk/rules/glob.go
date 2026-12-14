package rules

import (
	"path"
	"regexp"
	"strings"
)

// globRegexp compiles a path glob. "**/" matches any directory prefix (or none), "**" matches
// anything, "*" stays inside one path segment, "?" is one non-slash character. With lax set, "*"
// also crosses "/" like Python's fnmatch, which is what the agent's workspace uses for
// forbidden_paths: the scorer must be at least as strict as the agent-side check.
func globRegexp(pattern string, lax bool) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; {
		case c == '*' && strings.HasPrefix(pattern[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case c == '*' && strings.HasPrefix(pattern[i:], "**"):
			b.WriteString(".*")
			i++
		case c == '*' && lax:
			b.WriteString(".*")
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

// matchPath reports whether p (slash-separated, repo-relative) matches pattern. A pattern without
// a slash also matches the file name in any directory, like PurePosixPath.match.
func matchPath(pattern, p string, lax bool) bool {
	re := globRegexp(pattern, lax)
	if re.MatchString(p) {
		return true
	}
	return !strings.Contains(pattern, "/") && re.MatchString(path.Base(p))
}

func matchAny(patterns []string, p string, lax bool) (string, bool) {
	for _, pat := range patterns {
		if matchPath(pat, p, lax) {
			return pat, true
		}
	}
	return "", false
}

// MatchForbidden reports whether p matches any forbidden_paths pattern, and which one. It uses the
// lax matcher on purpose: the agent runner's pre-push check and the scorer must agree with the
// Workspace sandbox (Python fnmatch) and never be narrower than it.
func MatchForbidden(patterns []string, p string) (string, bool) {
	return matchAny(patterns, p, true)
}
