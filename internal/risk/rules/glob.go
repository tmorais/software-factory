package rules

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

// globRegexp compiles a path glob. "**/" matches any directory prefix (or none), "**" matches
// anything, "*" stays inside one path segment, "?" is one non-slash character. With lax set, "*" and "?"
// also cross "/" like Python's fnmatch, which is what the agent's workspace uses for
// forbidden_paths: the scorer must be at least as strict as the agent-side check.
func globRegexp(pattern string, lax bool) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	if lax {
		b.WriteString("(?s)")
	}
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
		case c == '?' && lax:
			b.WriteString(".")
		case c == '[' && lax:
			class, end := characterClass(pattern[i:])
			b.WriteString(class)
			i += end - 1
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

// characterClass translates fnmatch brackets. Malformed opening brackets are
// literals. Quoting each rune prevents regex syntax leaking out of the class.
func characterClass(pattern string) (string, int) {
	start := 1
	negated := strings.HasPrefix(pattern, "[!")
	if negated {
		start++
	}
	end := start
	if end < len(pattern) && pattern[end] == ']' {
		end++
	}
	for end < len(pattern) && pattern[end] != ']' {
		end++
	}
	if end == len(pattern) {
		return `\[`, 1
	}
	var b strings.Builder
	chars := []rune(pattern[start:end])
	for len(chars) > 0 {
		if len(chars) >= 3 && chars[1] == '-' {
			if chars[0] <= chars[2] {
				fmt.Fprintf(&b, `\x{%x}-\x{%x}`, chars[0], chars[2])
			}
			chars = chars[3:]
		} else {
			fmt.Fprintf(&b, `\x{%x}`, chars[0])
			chars = chars[1:]
		}
	}
	if b.Len() == 0 {
		if negated {
			return ".", end + 1
		}
		return `[^\x00-\x{10ffff}]`, end + 1
	}
	if negated {
		return "[^" + b.String() + "]", end + 1
	}
	return "[" + b.String() + "]", end + 1
}

// matchPath reports whether p (slash-separated, repo-relative) matches pattern. A pattern without
// a slash also matches the file name in any directory, like PurePosixPath.match.
func matchPath(pattern, p string, lax bool) bool {
	re := globRegexp(pattern, lax)
	if re.MatchString(p) {
		return true
	}
	if !lax {
		return !strings.Contains(pattern, "/") && re.MatchString(path.Base(p))
	}
	// PurePosixPath.match also compares relative patterns component by
	// component from the right. A wildcard here cannot absorb extra segments.
	if path.IsAbs(pattern) || pattern == "" {
		return false
	}
	parts := strings.FieldsFunc(pattern, func(r rune) bool { return r == '/' })
	clean := parts[:0]
	for _, part := range parts {
		if part != "." {
			clean = append(clean, part)
		}
	}
	parts = clean
	names := strings.Split(p, "/")
	if len(parts) == 0 || len(parts) > len(names) {
		return false
	}
	for i, part := range parts {
		if !globRegexp(part, true).MatchString(names[len(names)-len(parts)+i]) {
			return false
		}
	}
	return true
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
