package agenthttp

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// git runs git against a repository whose metadata (gitDir) lives outside the
// agent-writable work tree. The agent can rewrite anything under workTree,
// including a planted .git directory, so every invocation:
//   - passes --git-dir/--work-tree explicitly (a .git in the tree is never consulted),
//   - disables hooks and fsmonitor,
//   - passes credentials per command via GIT_CONFIG_* env, never in a remote URL or config file.
type git struct {
	gitDir   string
	workTree string
	token    string // optional; sent as an http.extraheader for this command only
	remote   string // fetch/push URL (no credentials)
}

// safety flags applied to every command (P08).
var gitSafety = []string{
	"-c", "core.hooksPath=/dev/null",
	"-c", "core.fsmonitor=false",
	"-c", "core.sshCommand=false",
	"-c", "protocol.ext.allow=never",
	"-c", "commit.gpgsign=false",
}

func (g git) run(ctx context.Context, args ...string) (string, error) {
	full := append([]string{}, gitSafety...)
	full = append(full, "--git-dir="+g.gitDir)
	if g.workTree != "" {
		full = append(full, "--work-tree="+g.workTree)
	}
	full = append(full, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = g.env()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		// Never include args or env in errors: they may reveal paths; the token is only in env.
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, redact(strings.TrimSpace(stderr.String()), g.token))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func (g git) env() []string {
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
	if g.token != "" {
		basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + g.token))
		env = append(env,
			"GIT_CONFIG_COUNT=1",
			"GIT_CONFIG_KEY_0=http.extraheader",
			"GIT_CONFIG_VALUE_0=AUTHORIZATION: basic "+basic,
		)
	}
	return env
}

func redact(s, token string) string {
	if token == "" {
		return s
	}
	s = strings.ReplaceAll(s, token, "***")
	return strings.ReplaceAll(s, base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token)), "***")
}
