package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tmorais/software-factory/internal/api"
)

// TestMain lets a test run this binary as factoryd itself (see TestAdapterRefusalAtStartup).
func TestMain(m *testing.M) {
	if os.Getenv("FACTORYD_RUN_MAIN") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// spec: S269-1
// spec: S269-2
// spec: S269-3
func TestCheckAdaptersRealMerge(t *testing.T) {
	for _, agent := range []string{"http", "hybrid"} {
		for _, policy := range []string{"legacy", "cedar"} {
			for _, ci := range []string{"fake", "container"} {
				for _, risk := range []string{"fake", "rules"} {
					t.Run(strings.Join([]string{agent, policy, ci, risk}, "/"), func(t *testing.T) {
						err := checkAdapters(api.AdapterModes{Agent: agent, CI: ci, Risk: risk, Lander: "github", Policy: policy})
						if ci == "container" && risk == "rules" {
							require.NoError(t, err)
							return
						}
						require.Error(t, err)
						for want, missing := range map[string]bool{
							"-risk=rules (FACTORY_RISK=rules)":     risk != "rules",
							"-ci=container (FACTORY_CI=container)": ci != "container",
						} {
							require.Equal(t, missing, strings.Contains(err.Error(), want), "%q in %q", want, err)
						}
					})
				}
			}
		}
	}
}

// spec: S269-5
func TestCheckAdaptersFakeMerge(t *testing.T) {
	for _, ci := range []string{"fake", "container"} {
		for _, risk := range []string{"fake", "rules"} {
			for _, policy := range []string{"legacy", "cedar"} {
				require.NoError(t, checkAdapters(api.AdapterModes{CI: ci, Risk: risk, Lander: "fake", Policy: policy}),
					fmt.Sprintf("ci=%s risk=%s policy=%s", ci, risk, policy))
			}
		}
	}
}

// spec: S269-4
func TestAdapterRefusalAtStartup(t *testing.T) {
	const (
		risk = "-risk=rules (FACTORY_RISK=rules)"
		ci   = "-ci=container (FACTORY_CI=container)"
		both = "-lander=github needs " + risk + " and " + ci
	)
	for name, tc := range map[string]struct {
		args, env []string
		want      string
	}{
		"flags":        {args: []string{"-lander=github"}, want: both},
		"environment":  {env: []string{"FACTORY_LANDER=github"}, want: both},
		"api only":     {args: []string{"-lander=github", "-worker=false"}, want: both},
		"ci missing":   {args: []string{"-lander=github", "-risk=rules"}, want: "-lander=github needs " + ci},
		"risk missing": {args: []string{"-lander=github", "-ci=container"}, want: "-lander=github needs " + risk},
	} {
		t.Run(name, func(t *testing.T) {
			// Closed ports: the process must not depend on, or reach, a stack running on this machine.
			cmd := exec.Command(os.Args[0], append([]string{"-temporal=127.0.0.1:1", "-flagd-host=127.0.0.1", "-flagd-port=1", "-addr=127.0.0.1:0"}, tc.args...)...)
			cmd.Env = append([]string{"FACTORYD_RUN_MAIN=1"}, tc.env...)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			require.ErrorAs(t, err, &exit, "output: %s", out)
			require.Contains(t, string(out), tc.want)
			if name == "risk missing" { // its message is a prefix of the two-setting one
				require.NotContains(t, string(out), ci)
			}
		})
	}
}

// profile is the adapter settings one documented setup selects; unset ones take the binary default.
func profile(t *testing.T, pairs [][]string) api.AdapterModes {
	t.Helper()
	m := api.AdapterModes{CI: "fake", Risk: "fake", Lander: "fake"}
	for _, p := range pairs {
		switch strings.ToUpper(p[1]) {
		case "CI":
			m.CI = p[2]
		case "RISK":
			m.Risk = p[2]
		case "LANDER":
			m.Lander = p[2]
		}
	}
	return m
}

// spec: S269-6
func TestDocumentedProfilesPassAdapterCheck(t *testing.T) {
	read := func(path string) []string {
		b, err := os.ReadFile("../../" + path)
		require.NoError(t, err)
		return strings.Split(string(b), "\n")
	}
	env := regexp.MustCompile(`FACTORY_(CI|RISK|LANDER)=(\w+)`)
	compose := regexp.MustCompile(`FACTORY_(CI|RISK|LANDER): \$\{FACTORY_\w+:-(\w+)\}`)
	flags := regexp.MustCompile(`-(ci|risk|lander)=(\w+)`)
	find := func(re *regexp.Regexp, path string, keep func(string) bool) [][]string {
		var out [][]string
		for _, line := range read(path) {
			if keep(line) {
				out = append(out, re.FindAllStringSubmatch(line, -1)...)
			}
		}
		require.NotEmpty(t, out, "no adapter settings found in %s", path)
		return out
	}
	all := func(string) bool { return true }
	for _, path := range []string{"README.md", "docs/blueprint/platform/01-local-profile.md"} {
		recipes := 0
		for _, line := range read(path) {
			if strings.Contains(line, "FACTORY_LANDER=github") && strings.Contains(line, "make up-app") {
				recipes++
				require.NoError(t, checkAdapters(profile(t, env.FindAllStringSubmatch(line, -1))), "%s: %s", path, line)
			}
		}
		require.NotZero(t, recipes, "no recipe found in %s", path)
	}

	require.NoError(t, checkAdapters(profile(t, nil)), "binary defaults")
	for path, m := range map[string]api.AdapterModes{
		"deploy/local/docker-compose.yml": profile(t, find(compose, "deploy/local/docker-compose.yml", all)),
		"deploy/local/self-hosting.env.example": profile(t, find(env, "deploy/local/self-hosting.env.example",
			func(l string) bool { return strings.HasPrefix(l, "FACTORY_") })),
		"scripts/console-demo.sh": profile(t, find(flags, "scripts/console-demo.sh", all)),
	} {
		require.NoError(t, checkAdapters(m), path)
	}
}
