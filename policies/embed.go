// Package policies embeds the Cedar policy files, the single source of truth for the policy gate
// in both profiles (ADR-0018). The `aws` profile loads the same files into Verified Permissions.
package policies

import "embed"

// FS holds *.cedar (policies) and *.cedarschema (schema).
//
//go:embed *.cedar *.cedarschema
var FS embed.FS
