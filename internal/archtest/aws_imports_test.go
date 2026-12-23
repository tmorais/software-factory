// Package archtest holds architecture fitness functions that run in `go test ./...`.
package archtest

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	modulePrefix = "github.com/tmorais/software-factory/"
	awsSDK       = "github.com/aws/aws-sdk-go-v2"
)

// TestAWSSDKOnlyInAWSAdapters enforces invariant 9 (ADR-0014): the AWS SDK may be reached,
// directly or transitively, only from packages that sit under an `aws` path element.
// `go list` reports each package's full dependency set (test files included), so a forbidden
// import is caught even when it arrives through a helper package. The one exception is cmd/factoryd,
// which wires the intake adapter (ADR-0028): it may reach the SDK through it, but not import it.
func TestAWSSDKOnlyInAWSAdapters(t *testing.T) {
	cmd := exec.Command("go", "list", "-test", "-f", `{{.ImportPath}}|{{join .Deps " "}}|{{join .Imports " "}} {{join .TestImports " "}} {{join .XTestImports " "}}`, "./...")
	cmd.Dir = "../.."
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	require.NoError(t, err, stderr.String())
	require.Empty(t, awsViolations(string(out)),
		"the AWS SDK may only be imported (even transitively) by packages under an `aws` path element (ADR-0014)")
}

func TestAWSViolations(t *testing.T) {
	const m = modulePrefix
	cases := []struct {
		name string
		list string
		want []string
	}{
		{"clean", m + "internal/api|fmt net/http\n", nil},
		{"direct", m + "internal/api|fmt " + awsSDK + "/config\n", []string{m + "internal/api"}},
		{"transitive test variant", m + "internal/x [" + m + "internal/x.test]|" + awsSDK + "\n", []string{m + "internal/x"}},
		{"allowed aws adapter", m + "internal/store/aws|" + awsSDK + "/service/sts\n", nil},
		{"allowed nested under aws", m + "internal/aws/dynamo|" + awsSDK + "\n", nil},
		{"factoryd may reach the SDK through an adapter", m + "cmd/factoryd|" + awsSDK + "|" + m + "internal/intake/aws\n", nil}, // spec: S278-17
		{"factoryd may not import the SDK", m + "cmd/factoryd|" + awsSDK + "|fmt " + awsSDK + "/aws\n", []string{m + "cmd/factoryd"}},
		{"factoryd test files may not either", m + "cmd/factoryd [" + m + "cmd/factoryd.test]|" + awsSDK + "|" + awsSDK + "/service/dynamodb\n", []string{m + "cmd/factoryd"}},
		{"only factoryd is exempt", m + "cmd/wocompile|" + awsSDK + "|" + m + "internal/intake/aws\n", []string{m + "cmd/wocompile"}},
		{"awsome is not aws", m + "internal/awsome|" + awsSDK + "\n", []string{m + "internal/awsome"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, awsViolations(c.list))
		})
	}
}

// awsViolations parses `go list -f '{{.ImportPath}}|{{join .Deps " "}}'` output.
func awsViolations(list string) []string {
	var bad []string
	seen := map[string]bool{}
	for _, line := range strings.Split(list, "\n") {
		pkg, rest, ok := strings.Cut(line, "|")
		if !ok {
			continue
		}
		pkg, _, _ = strings.Cut(pkg, " ")                                   // "p [p.test]" -> "p"
		pkg = strings.TrimSuffix(strings.TrimSuffix(pkg, ".test"), "_test") // test variants
		deps, direct, _ := strings.Cut(rest, "|")
		if pkg == modulePrefix+"cmd/factoryd" {
			deps = direct
		}
		if !strings.Contains(deps, awsSDK) || inAWSAdapter(pkg) || seen[pkg] {
			continue
		}
		seen[pkg] = true
		bad = append(bad, pkg)
	}
	return bad
}

func inAWSAdapter(pkg string) bool {
	for _, seg := range strings.Split(strings.TrimPrefix(pkg, modulePrefix), "/") {
		if seg == "aws" {
			return true
		}
	}
	return false
}
