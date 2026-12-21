package agenthttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/risk/rules"
)

// Fake credentials are assembled at run time so this file never contains a literal token.
var (
	fakeGHToken = "gh" + "p_" + strings.Repeat("a1B2", 6)
	fakeAWSKey  = "AK" + "IA" + strings.Repeat("Q7", 8)
)

type auditRec struct {
	events []playbook.AuditEvent
	err    error
}

func (a *auditRec) Emit(_ context.Context, ev playbook.AuditEvent) error {
	a.events = append(a.events, ev)
	return a.err
}

// agentDoes makes the fixture agent run fn in the work tree.
func (f *fixture) agentDoes(fn func(ws string)) {
	f.agent = func(w http.ResponseWriter, p map[string]any) {
		fn(p["workspace"].(string))
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed", "model": "m", "summary": "done"})
	}
}

func write(t *testing.T, ws, rel, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(ws, rel)), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(ws, rel), []byte(content), 0o644))
}

func remoteHasBranch(f *fixture, branch string) bool {
	return exec.Command("git", "--git-dir="+f.remote, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Run() == nil
}

// spec: S65-1
// spec: S49-3
// spec: S114-3
func TestForbiddenPathFailsBeforePush(t *testing.T) {
	f := newFixture(t)
	a := &auditRec{}
	f.runner.Audit = a
	f.agentDoes(func(ws string) {
		write(t, ws, "requirements.txt", "requests==2.32.3\n")
		write(t, ws, ".github/workflows/ci.yml", "name: SECRET-BODY-TEXT\n")
	})
	w := wo()
	w.Policy.ForbiddenPaths = []string{".github/**"}
	_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: w})
	require.Error(t, err)
	require.Equal(t, ErrTypePrePush, nonRetryableType(err))
	require.Contains(t, err.Error(), ".github/workflows/ci.yml")
	require.Contains(t, err.Error(), ".github/**")
	require.NotContains(t, err.Error(), "SECRET-BODY-TEXT")
	require.False(t, remoteHasBranch(f, "factory/wo-test-1"))
	require.Empty(t, f.ghCalls, "no PR is opened")
}

// spec: S65-2
func TestSecretFailsBeforePushAndIsNeverQuoted(t *testing.T) {
	f := newFixture(t)
	a := &auditRec{}
	f.runner.Audit = a
	f.agentDoes(func(ws string) {
		write(t, ws, "cfg/app.txt", "a\nb\ntoken is "+fakeGHToken+"\nd\n")
	})
	_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo()})
	require.Equal(t, ErrTypePrePush, nonRetryableType(err))
	require.Contains(t, err.Error(), "secret pattern github-token at cfg/app.txt:3")
	require.NotContains(t, err.Error(), fakeGHToken)
	require.False(t, remoteHasBranch(f, "factory/wo-test-1"))
	require.Len(t, a.events, 1)
	b, _ := json.Marshal(a.events[0])
	require.NotContains(t, string(b), fakeGHToken)
}

// spec: S65-3
func TestCleanChangeStillPushes(t *testing.T) {
	f := newFixture(t)
	a := &auditRec{}
	f.runner.Audit = a
	w := wo()
	w.Policy.ForbiddenPaths = []string{".github/**", "policies/**"}
	res, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: w})
	require.NoError(t, err)
	require.Equal(t, res.HeadSHA, remoteHead(t, f, "factory/wo-test-1"))
	require.Equal(t, 7, res.PRNumber)
	require.Empty(t, a.events)
}

// spec: S65-4
func TestAutoFixRunsTheSameCheck(t *testing.T) {
	for name, fn := range map[string]func(ws string){
		"forbidden": func(ws string) { write(t, ws, "policies/new.cedar", "x\n") },
		"secret":    func(ws string) { write(t, ws, "x.env", "KEY="+fakeAWSKey+"\n") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			w := wo()
			w.Policy.ForbiddenPaths = []string{"policies/**"}
			first, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: w})
			require.NoError(t, err)
			f.agentDoes(fn)
			_, err = f.runner.AutoFix(context.Background(), playbook.AutoFixRequest{
				WorkOrder: w, Agent: first, Checks: playbook.ChecksResult{Failures: []string{"unit-tests"}}, Attempt: 1})
			require.Equal(t, ErrTypePrePush, nonRetryableType(err))
			require.NotContains(t, err.Error(), fakeAWSKey)
			require.Equal(t, first.HeadSHA, remoteHead(t, f, "factory/wo-test-1"), "remote head unchanged")
		})
	}
}

// spec: S65-5
func TestGlobSemanticsMatchTheSandbox(t *testing.T) {
	cases := []struct {
		pattern, path string
		want          bool
	}{
		{"infra/prod/**", "infra/prod/main.tf", true},
		{"infra/prod/**", "infra/prod/a/b/c.tf", true},
		{"infra/prod/**", "infra/dev/main.tf", false},
		{"secrets/*", "secrets/a/b/key", true}, // fnmatch: * crosses /
		{"AGENTS.md", "AGENTS.md", true},
		{"AGENTS.md", "docs/AGENTS.md", true}, // slash-less pattern matches a nested file name
		{"AGENTS.md", "AGENTS.md.bak", false},
		{"internal/workorder/charter.go", "internal/workorder/charter.go", true},
		{"internal/workorder/charter.go", "internal/workorder/charter_test.go", false},
		{"**/x.go", "x.go", true}, // documented difference: Go is never narrower than Python
		{"**/x.go", "a/b/x.go", true},
		{"deploy/flags/**", "deploy/flags/flagd.json", true},
		{"deploy/flags/**", "deploy/flagsx/a", false},
		{"?.md", "a.md", true},
		{"a?b", "a/b", true},
		{"café/[a-z].txt", "extra/café/z.txt", true},
		{"pkg/[!a-z].go", "pkg/a.go", false},
		{"pkg/[!a-z].go", "pkg/B.go", true},
		{"pkg/[!a-z].go", "deep/pkg/B.go", true},
		{"pkg/*", "deep/pkg/x/y", false},
		{"file[", "file[", true},
		{"[z-a]", "x", false},
		{"literal/dir/file", "sub/literal/dir/file", true},
		{"?.md", "ab.md", false},
	}
	for _, c := range cases {
		_, got := rules.MatchForbidden([]string{c.pattern}, c.path)
		require.Equal(t, c.want, got, "%s vs %s", c.pattern, c.path)
	}
	// And through the check itself: a non-matching path is not refused.
	f := newFixture(t)
	w := wo()
	w.Policy.ForbiddenPaths = []string{"infra/prod/**"}
	_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: w})
	require.NoError(t, err)
}

// spec: S65-6
func TestRenamesAndDeletionsOfForbiddenFilesAreBlocked(t *testing.T) {
	cases := map[string]struct {
		do   func(ws string)
		want string
	}{
		"delete": {func(ws string) { require.NoError(t, os.Remove(filepath.Join(ws, "policies/a.cedar"))) }, "policies/a.cedar"},
		"rename out of": {func(ws string) {
			require.NoError(t, os.Rename(filepath.Join(ws, "policies/a.cedar"), filepath.Join(ws, "moved.cedar")))
		}, "policies/a.cedar"},
		"rename into": {func(ws string) {
			require.NoError(t, os.MkdirAll(filepath.Join(ws, "policies"), 0o755))
			require.NoError(t, os.Rename(filepath.Join(ws, "notes.md"), filepath.Join(ws, "policies/notes.md")))
		}, "policies/notes.md"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.agentDoes(c.do)
			w := wo()
			w.Policy.ForbiddenPaths = []string{"policies/**"}
			_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: w})
			require.Equal(t, ErrTypePrePush, nonRetryableType(err), "%v", err)
			require.Contains(t, err.Error(), c.want)
			require.False(t, remoteHasBranch(f, "factory/wo-test-1"))
		})
	}
}

// spec: S65-7
func TestCheckIsBoundedByTheStagedDiff(t *testing.T) {
	stage := func(t *testing.T, files map[string]string) forge.Git {
		dir := t.TempDir()
		g := forge.Git{GitDir: filepath.Join(dir, "g.git"), WorkTree: filepath.Join(dir, "w")}
		require.NoError(t, os.MkdirAll(g.WorkTree, 0o755))
		require.NoError(t, g.Init(context.Background()))
		for rel, c := range files {
			write(t, g.WorkTree, rel, c)
		}
		_, err := g.Run(context.Background(), "add", "--all")
		require.NoError(t, err)
		return g
	}
	lines := func(n int) string { return strings.Repeat("x\n", n) }

	t.Run("too many added lines", func(t *testing.T) {
		g := stage(t, map[string]string{"a.txt": lines(11)})
		ref, err := prePush{maxAddedLines: 10}.check(context.Background(), g)
		require.NoError(t, err)
		require.NotNil(t, ref)
		require.Equal(t, "too-large", ref.kind)
		require.Contains(t, ref.findings[0], "diff too large to scan: 1 files / 11 added lines (caps 2000 / 10)")
		require.Equal(t, ErrTypePrePush, nonRetryableType(ref.error()))
	})
	t.Run("too many paths", func(t *testing.T) {
		g := stage(t, map[string]string{"a": "1\n", "b": "1\n", "c": "1\n"})
		ref, err := prePush{maxPaths: 2}.check(context.Background(), g)
		require.NoError(t, err)
		require.Equal(t, "too-large", ref.kind)
	})
	t.Run("at the cap is scanned, and a secret there is found", func(t *testing.T) {
		g := stage(t, map[string]string{"a.txt": lines(9) + fakeGHToken + "\n"})
		ref, err := prePush{maxAddedLines: 10}.check(context.Background(), g)
		require.NoError(t, err)
		require.Equal(t, "secret", ref.kind)
		require.Equal(t, []string{"secret pattern github-token at a.txt:10"}, ref.findings)
	})
	t.Run("binary is not content-scanned but its path is checked", func(t *testing.T) {
		g := stage(t, map[string]string{"img.bin": "\x00\x01" + fakeGHToken + "\x00", "policies/p.bin": "\x00\x01\x02"})
		ref, err := prePush{forbidden: []string{"policies/**"}}.check(context.Background(), g)
		require.NoError(t, err)
		require.Equal(t, "forbidden-path", ref.kind)
		g2 := stage(t, map[string]string{"img.bin": "\x00\x01" + fakeGHToken + "\x00"})
		ref, err = prePush{}.check(context.Background(), g2)
		require.NoError(t, err)
		require.Nil(t, ref)
	})
	t.Run("reason lists at most 20 findings", func(t *testing.T) {
		var fs []string
		for i := 0; i < 25; i++ {
			fs = append(fs, "f")
		}
		require.Contains(t, refusal{kind: "secret", findings: fs}.error().Error(), "and 5 more")
	})
}

// spec: S65-8
func TestRefusalIsAudited(t *testing.T) {
	run := func(a playbook.AuditSink) (error, *auditRec) {
		f := newFixture(t)
		rec, _ := a.(*auditRec)
		f.runner.Audit = a
		f.agentDoes(func(ws string) { write(t, ws, "policies/new.cedar", "x\n"); write(t, ws, "k.txt", fakeGHToken+"\n") })
		w := wo()
		w.Policy.ForbiddenPaths = []string{"policies/**"}
		_, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: w})
		return err, rec
	}
	t.Run("one event", func(t *testing.T) {
		err, rec := run(&auditRec{})
		require.Equal(t, ErrTypePrePush, nonRetryableType(err))
		require.Len(t, rec.events, 1)
		ev := rec.events[0]
		require.Equal(t, AuditPushRefused, ev.Type)
		require.Equal(t, "wo-test-1", ev.WorkOrderID)
		require.Equal(t, "factory/wo-test-1", ev.Attrs["branch"])
		require.Equal(t, "forbidden-path", ev.Attrs["kind"])
		require.Contains(t, ev.Attrs["findings"], "policies/new.cedar")
		require.NotContains(t, ev.Attrs["findings"], fakeGHToken)
	})
	t.Run("nil sink still refuses", func(t *testing.T) {
		err := func() error {
			f := newFixture(t)
			f.agentDoes(func(ws string) { write(t, ws, "policies/x", "x\n") })
			w := wo()
			w.Policy.ForbiddenPaths = []string{"policies/**"}
			_, e := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: w})
			return e
		}()
		require.Equal(t, ErrTypePrePush, nonRetryableType(err))
	})
	t.Run("failing sink does not hide the refusal", func(t *testing.T) {
		err, _ := run(&auditRec{err: errors.New("sink down")})
		require.Equal(t, ErrTypePrePush, nonRetryableType(err))
	})
}

func TestEverySecretRuleFires(t *testing.T) {
	samples := map[string]string{
		"github-token":    fakeGHToken,
		"github-pat":      "github" + "_pat_" + strings.Repeat("Z9", 12),
		"anthropic-key":   "sk" + "-ant-" + "abc",
		"api-key":         "key=sk" + "-" + strings.Repeat("k1", 12),
		"aws-access-key":  fakeAWSKey,
		"private-key":     "-----BEGIN " + "RSA PRIVATE KEY-----",
		"dsn-credentials": "postgres://user:" + "hunter2@db:5432/x",
	}
	for rule, s := range samples {
		hits := scanDiff("diff --git a/f b/f\n+++ b/f\n@@ -0,0 +1 @@\n+" + s + "\n")
		require.Equal(t, []string{"secret pattern " + rule + " at f:1"}, hits, rule)
	}
	// No password, no finding; plain prose is clean.
	require.Empty(t, scanDiff("+++ b/f\n@@ -0,0 +1 @@\n+postgres://user@db/x and sk-short\n"))
}
