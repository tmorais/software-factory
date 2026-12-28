package scripts_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// demoToken is the throwaway owner token the test stack keeps in its state directory.
var demoToken = strings.Repeat("d", 64)

func (f *fakeAPI) ownerHeader(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Authorization") == "Bearer "+demoToken {
		return true
	}
	w.WriteHeader(http.StatusUnauthorized)
	return false
}

// fakeAPI is a minimal Factory API: it knows which ids exist and records submissions and decisions.
type fakeAPI struct {
	mu        sync.Mutex
	existing  map[string]string // id -> status
	submitted []map[string]any
	decisions []string
}

func newFakeAPI(t *testing.T, existing map[string]string) (*fakeAPI, string) {
	t.Helper()
	f := &fakeAPI{existing: existing}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/workorders/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		st, ok := f.existing[r.PathValue("id")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": st})
	})
	mux.HandleFunc("POST /v1/workorders", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if !f.ownerHeader(w, r) {
			return
		}
		var wo map[string]any
		_ = json.NewDecoder(r.Body).Decode(&wo)
		f.submitted = append(f.submitted, wo)
		f.existing[wo["id"].(string)] = "accepted"
		w.WriteHeader(http.StatusAccepted)
	})
	mux.HandleFunc("POST /v1/workorders/{id}/decision", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if !f.ownerHeader(w, r) {
			return
		}
		b, _ := io.ReadAll(r.Body)
		f.decisions = append(f.decisions, r.PathValue("id")+" "+string(b))
		w.WriteHeader(http.StatusAccepted)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, srv.URL
}

// shim is a fake `docker` on PATH. It answers `inspect <name>` and `exec ... task-queue describe` from knobs so the
// verification logic runs without Docker. Nothing in the tests ever reaches a real container.
const shim = `#!/bin/sh
case "$1" in
inspect)
  jq -n --arg ip "${SHIM_BIND_IP:-127.0.0.1}" --arg label "${SHIM_LABEL:-1}" --argjson running "${SHIM_RUNNING:-true}" \
    '[{State:{Running:$running},Config:{Labels:{"sf.console-demo":$label}},HostConfig:{PortBindings:{"5432/tcp":[{HostIp:$ip,HostPort:"1"}]}}}]' ;;
exec)
  jq -n --argjson ids "${SHIM_POLLERS:-[\"$SHIM_PID@host@\"]}" '{pollers: ($ids | map({identity: .}))}' ;;
esac
`

type stack struct {
	api *fakeAPI
	env []string
	dir string
}

// newStack returns a fake API plus an environment that makes verification pass: this test process is the
// recorded worker and the only listener on the API port, and the fake docker reports healthy demo containers.
func newStack(t *testing.T, existing map[string]string) *stack {
	t.Helper()
	f, url := newFakeAPI(t, existing)
	bin := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, "docker"), []byte(shim), 0o755))
	state := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(state, "factoryd.pid"), []byte(fmt.Sprint(os.Getpid())), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(state, "token"), []byte(demoToken+"\n"), 0o600))
	return &stack{api: f, dir: state, env: []string{
		"DEMO_API=" + url, "DEMO_STATE_DIR=" + state, "SHIM_PID=" + fmt.Sprint(os.Getpid()),
		"PATH=" + bin + ":" + os.Getenv("PATH"),
	}}
}

// demo runs scripts/console-demo.sh from the repo root with a clean credential environment.
func demo(t *testing.T, env []string, args ...string) (string, error) {
	t.Helper()
	for _, bin := range []string{"curl", "jq", "bash", "lsof"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not installed", bin)
		}
	}
	cmd := exec.Command("scripts/console-demo.sh", args...)
	cmd.Dir = ".."
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func ids(f *fakeAPI) []string {
	var out []string
	for _, wo := range f.submitted {
		out = append(out, wo["id"].(string))
	}
	return out
}

func TestSubmitBoundedFreshIDs(t *testing.T) {
	// spec: S93-1
	st := newStack(t, map[string]string{})
	out, err := demo(t, st.env, "submit", "2")
	require.NoError(t, err, out)
	require.Len(t, st.api.submitted, 2)
	// Recovery order first: the A3 dependency upgrade, so fake CI's single failure lands on it.
	require.Equal(t, "dependency-upgrade", st.api.submitted[0]["work_class"])
	require.Equal(t, "A3", st.api.submitted[0]["autonomy_level"])
	require.Equal(t, "feature", st.api.submitted[1]["work_class"])
	require.Contains(t, out, "SIMULATED")
	require.Contains(t, out, "Stop:")
	// spec: S104-1
	require.Contains(t, out, "Watch http://127.0.0.1:18088/ (read-only).")
}

func TestDecideOnlyDemoOrdersAwaitingHuman(t *testing.T) {
	// spec: S93-2
	year := currentYear(t)
	demoID := fmt.Sprintf("wo-%s-980001", year)
	realID := fmt.Sprintf("wo-%s-000124", year)
	st := newStack(t, map[string]string{demoID: "awaiting-human", realID: "awaiting-human", "wo-" + year + "-980002": "landed"})

	// Submitting never decides: a waiting order stays waiting until the operator answers.
	_, err := demo(t, st.env, "submit", "2")
	require.NoError(t, err)
	require.Empty(t, st.api.decisions)

	out, err := demo(t, st.env, "decide", demoID, "approve")
	require.NoError(t, err, out)
	require.Len(t, st.api.decisions, 1)
	require.Contains(t, st.api.decisions[0], `"approve":true`)

	for _, id := range []string{realID, "wo-" + year + "-980002"} { // non-demo id; demo id not waiting
		out, err = demo(t, st.env, "decide", id, "approve")
		require.Error(t, err, out)
	}
	require.Len(t, st.api.decisions, 1)
}

func TestRefusesUnsafeTargetOrEnvironmentBeforeSubmitting(t *testing.T) {
	// spec: S93-3
	st := newStack(t, map[string]string{})
	good := st.env[0]
	port := strings.TrimPrefix(good, "DEMO_API=http://127.0.0.1:")
	withAPI := func(api string) []string { return append([]string{"DEMO_API=" + api}, st.env[1:]...) }
	cases := map[string][]string{
		"non-loopback":      withAPI("http://example.com:8080"),
		"https":             withAPI("https://127.0.0.1:" + port),
		"look-alike suffix": withAPI("http://127.0.0.1.evil.example:" + port),
		"userinfo":          withAPI("http://127.0.0.1:" + port + "@evil.example"),
		"userinfo prefix":   withAPI("http://127.0.0.1@evil.example:80"),
		"hostname":          withAPI("http://localhost:" + port),
		"path":              withAPI("http://127.0.0.1:" + port + "/x"),
		"trailing slash":    withAPI("http://127.0.0.1:" + port + "/"),
		"query":             withAPI("http://127.0.0.1:" + port + "?a=b"),
		"no port":           withAPI("http://127.0.0.1"),
		"port zero":         withAPI("http://127.0.0.1:0"),
		"port too large":    withAPI("http://127.0.0.1:99999"),
		"shared API port":   withAPI("http://127.0.0.1:8080"),
		"shared console":    withAPI("http://127.0.0.1:8088"),
		"shared temporal":   withAPI("http://127.0.0.1:7233"),
		"github credential": append([]string{"GITHUB_TOKEN=x"}, st.env...),
		"model credential":  append([]string{"ANTHROPIC_API_KEY=x"}, st.env...),
		"aws credential":    append([]string{"AWS_ACCESS_KEY_ID=x"}, st.env...),
	}
	for name, env := range cases {
		for _, cmd := range [][]string{{"submit", "1"}, {"decide", "wo-" + currentYear(t) + "-980001", "approve"}} {
			out, err := demo(t, env, cmd...)
			require.Error(t, err, name+": "+out)
			require.Contains(t, out, "refused", name)
		}
	}
	require.Empty(t, st.api.submitted)
	require.Empty(t, st.api.decisions)
}

func TestRepeatKeepsPreviousAndStopsAtBound(t *testing.T) {
	// spec: S93-4
	year := currentYear(t)
	prev := fmt.Sprintf("wo-%s-980001", year)
	st := newStack(t, map[string]string{prev: "landed"})

	out, err := demo(t, st.env, "submit", "2")
	require.NoError(t, err, out)
	out, err = demo(t, st.env, "submit", "1")
	require.NoError(t, err, out)
	require.Equal(t, []string{
		fmt.Sprintf("wo-%s-980002", year), fmt.Sprintf("wo-%s-980003", year), fmt.Sprintf("wo-%s-980004", year),
	}, ids(st.api))
	require.Equal(t, "landed", st.api.existing[prev], "previous demo data is untouched")

	for _, n := range []string{"0", "5", "x"} {
		out, err = demo(t, st.env, "submit", n)
		require.Error(t, err, n+": "+out)
	}
	require.Len(t, st.api.submitted, 3, "a refused count submits nothing")
}

func TestPlanIsPrivateAndLoopbackOnly(t *testing.T) {
	// spec: S93-5
	out, err := demo(t, nil, "plan")
	require.NoError(t, err, out)
	for _, shared := range []string{":5432/", ":7233 ", "127.0.0.1:5432", "127.0.0.1:7233", ":8080 ", "localhost"} {
		require.NotContains(t, strings.ReplaceAll(out, "shared     ", ""), shared)
	}
	require.Contains(t, out, "database factory_demo")
	require.Contains(t, out, "-pg-dsn postgres://factory:factory@127.0.0.1:15432/factory_demo")
	require.Contains(t, out, "-temporal 127.0.0.1:17233")
	require.Contains(t, out, "-addr 127.0.0.1:18080")
	for _, pin := range []string{"-agent=fake", "-ci=fake", "-risk=fake", "-lander=fake", "-store=postgres", "-audit=postgres"} {
		require.Contains(t, out, pin)
	}
}

func TestRefusesUnverifiedWorkerOrStack(t *testing.T) {
	// spec: S93-6
	other := func(t *testing.T) *stack {
		return newStack(t, map[string]string{})
	}
	cases := map[string]func(*testing.T, *stack){
		"container not running":   func(t *testing.T, s *stack) { s.env = append(s.env, "SHIM_RUNNING=false") },
		"container not labelled":  func(t *testing.T, s *stack) { s.env = append(s.env, "SHIM_LABEL=0") },
		"container on all ifaces": func(t *testing.T, s *stack) { s.env = append(s.env, "SHIM_BIND_IP=0.0.0.0") },
		"no worker recorded":      func(t *testing.T, s *stack) { require.NoError(t, os.Remove(filepath.Join(s.dir, "factoryd.pid"))) },
		"recorded worker is dead": func(t *testing.T, s *stack) {
			require.NoError(t, os.WriteFile(filepath.Join(s.dir, "factoryd.pid"), []byte("999999"), 0o644))
		},
		"API served by another pid": func(t *testing.T, s *stack) {
			require.NoError(t, os.WriteFile(filepath.Join(s.dir, "factoryd.pid"), []byte("1"), 0o644))
		},
		"no poller":      func(t *testing.T, s *stack) { s.env = append(s.env, "SHIM_POLLERS=[]") },
		"foreign poller": func(t *testing.T, s *stack) { s.env = append(s.env, `SHIM_POLLERS=["4242@elsewhere@"]`) },
		"two pollers": func(t *testing.T, s *stack) {
			s.env = append(s.env, fmt.Sprintf(`SHIM_POLLERS=["%d@h@","4242@elsewhere@"]`, os.Getpid()))
		},
	}
	for name, mutate := range cases {
		st := other(t)
		mutate(t, st)
		for _, cmd := range [][]string{{"submit", "1"}, {"decide", "wo-" + currentYear(t) + "-980001", "approve"}} {
			out, err := demo(t, st.env, cmd...)
			require.Error(t, err, name+": "+out)
			require.Contains(t, out, "refused", name)
		}
		require.Empty(t, st.api.submitted, name)
		require.Empty(t, st.api.decisions, name)
	}
}

func currentYear(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("date", "+%Y").Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
}

func TestPlanListsLoopbackV1Console(t *testing.T) {
	// spec: S99-1
	out, err := demo(t, nil, "plan")
	require.NoError(t, err, out)
	require.Contains(t, out, "http://127.0.0.1:18088/ (v1, read-only")
	require.NotContains(t, out, "127.0.0.1:8088")
	require.Contains(t, out, "http://127.0.0.1:18080/v1/system")
}

func TestConsoleCaddyfileOnlyChangesUpstream(t *testing.T) {
	// spec: S99-2
	shipped, err := os.ReadFile("../deploy/docker/console/Caddyfile")
	require.NoError(t, err)
	st := newStack(t, map[string]string{})
	out, err := demo(t, st.env, "caddyfile")
	require.NoError(t, err, out)
	want := strings.Replace(string(shipped), "reverse_proxy factoryd:8080", "reverse_proxy sf-console-demo-factoryd:18080", 1)
	require.Equal(t, 1, strings.Count(string(shipped), "reverse_proxy factoryd:8080"))
	require.Equal(t, want, out)
	require.NotContains(t, out, "factoryd:8080")
}

func TestStartRefusesBusyConsolePort(t *testing.T) {
	// spec: S99-3
	l, err := net.Listen("tcp", "127.0.0.1:18088")
	if err != nil {
		t.Skip("18088 already in use on this machine")
	}
	defer l.Close()
	for _, p := range []string{"18080", "15432", "17233", "18233", "18013"} {
		if c, err := net.Dial("tcp", "127.0.0.1:"+p); err == nil {
			_ = c.Close()
			t.Skip("demo port " + p + " is in use on this machine")
		}
	}
	out, err := demo(t, nil, "start")
	require.Error(t, err)
	require.Contains(t, out, "127.0.0.1:18088")
	require.NotContains(t, out, "private stack up")
}
