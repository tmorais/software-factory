// Package forge holds the one definition of how the factory talks to git and GitHub
// (local profile, ADR-0014). Both the agent runner (internal/agenthttp) and the CI adapter
// (internal/cicontainer) use it, so the safety flags and token handling live in one place.
package forge

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"go.temporal.io/sdk/temporal"
)

// Git runs git against a repository whose metadata (GitDir) lives outside any tree an
// agent or repo code can write. Every invocation:
//   - passes --git-dir/--work-tree explicitly (a planted .git in the tree is never consulted),
//   - disables hooks and fsmonitor,
//   - passes credentials per command via GIT_CONFIG_* env, never in a remote URL or config file,
//   - runs with a clean environment; of the process's variables only PATH and the proxy settings reach git (ADR-0020).
type Git struct {
	GitDir   string
	WorkTree string      // empty for bare operations
	Tokens   TokenSource // optional; resolved per command, sent as an http.extraheader for that command only
	Remote   string      // fetch/push URL (no credentials)
}

// safety flags applied to every command (P08).
var gitSafety = []string{
	"-c", "core.hooksPath=/dev/null",
	"-c", "core.fsmonitor=false",
	"-c", "core.sshCommand=false",
	"-c", "protocol.ext.allow=never",
	"-c", "commit.gpgsign=false",
}

// proxyEnv is the only way out of the local profile's internal networks (ADR-0020).
var proxyEnv = []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy"}

// Run executes git with the safety flags. Errors never include args or env, and omit git's output unless every
// proxy URL is a plain scheme://host:port.
func (g Git) Run(ctx context.Context, args ...string) (string, error) {
	out, err := g.runRaw(ctx, args...)
	return strings.TrimSpace(out), err
}

// StagedPatch preserves whitespace on the last changed line and omits
// unchanged source, including Git's optional function names in hunk headers.
func (g Git) StagedPatch(ctx context.Context) (string, error) {
	patch, err := g.runRaw(ctx, "diff", "--cached", "--no-ext-diff", "--no-textconv", "--unified=0", "--binary", "HEAD")
	if err != nil {
		return "", err
	}
	return stripHeadings(patch), nil
}

func stripHeadings(patch string) string {
	lines := strings.Split(patch, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "@@ -") {
			if before, _, ok := strings.Cut(line, " @@"); ok {
				lines[i] = before + " @@"
			}
		}
	}
	return strings.Join(lines, "\n")
}

func (g Git) runRaw(ctx context.Context, args ...string) (string, error) {
	full := append([]string{}, gitSafety...)
	full = append(full, "--git-dir="+g.GitDir)
	if g.WorkTree != "" {
		full = append(full, "--work-tree="+g.WorkTree)
	}
	full = append(full, args...)
	tok, err := tokenOf(ctx, g.Tokens)
	if err != nil {
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = g.env(tok)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := Redact(strings.TrimSpace(stderr.String()), tok)
		if !proxiesArePlain() {
			msg = "git output withheld: the proxy URL is not a plain scheme://host:port"
		}
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, msg)
	}
	return stdout.String(), nil
}

// Init (re)creates an empty repository at GitDir with a separate work tree.
func (g Git) Init(ctx context.Context) error {
	if _, err := (Git{GitDir: g.GitDir}).Run(ctx, "init", "--quiet", "--bare"); err != nil {
		return err
	}
	_, err := (Git{GitDir: g.GitDir}).Run(ctx, "config", "core.bare", "false")
	return err
}

func (g Git) env(token string) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.TempDir(), // ignore any user/global config
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=software-factory",
		"GIT_AUTHOR_EMAIL=factory@users.noreply.github.com",
		"GIT_COMMITTER_NAME=software-factory",
		"GIT_COMMITTER_EMAIL=factory@users.noreply.github.com",
	}
	for _, k := range proxyEnv {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	if token != "" {
		basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
		env = append(env,
			"GIT_CONFIG_COUNT=1",
			"GIT_CONFIG_KEY_0=http.extraheader",
			"GIT_CONFIG_VALUE_0=AUTHORIZATION: basic "+basic,
		)
	}
	return env
}

// Redact removes the token (raw and in its basic-auth form) from s.
func Redact(s, token string) string {
	if token == "" {
		return s
	}
	s = strings.ReplaceAll(s, token, "***")
	return strings.ReplaceAll(s, base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token)), "***")
}

// plainProxy is a proxy URL with no userinfo, escapes, path or whitespace. A value missing its "@host"
// still looks like a host and port (spec 237).
var plainProxy = regexp.MustCompile(`^(https?|socks5h?)://([A-Za-z0-9.-]+|\[[0-9A-Fa-f:.]+\])(:[0-9]+)?/?$`)

// proxiesArePlain reports whether git's output can be shown. git decodes and re-encodes what it reads from a
// proxy URL before echoing it, so credentials cannot be reliably found in the output; instead anything that
// is not a plain scheme://host:port withholds it.
func proxiesArePlain() bool {
	for _, k := range proxyEnv {
		v := os.Getenv(k)
		if !strings.EqualFold(k, "NO_PROXY") && v != "" && !plainProxy.MatchString(v) {
			return false
		}
	}
	return true
}

// NonRetryable wraps err as a Temporal application error that is not retried.
func NonRetryable(typ string, err error) error {
	return temporal.NewNonRetryableApplicationError(err.Error(), typ, err)
}
