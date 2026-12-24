// Package slug turns titles into URL slugs.
package slug

import "strings"

// Make lowercases title and replaces each run of other characters than a-z and 0-9 with a dash.
func Make(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}
