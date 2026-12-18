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
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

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
		var wo map[string]any
		_ = json.NewDecoder(r.Body).Decode(&wo)
		f.submitted = append(f.submitted, wo)
		f.existing[wo["id"].(string)] = "accepted"
		w.WriteHeader(http.StatusAccepted)
	})
	mux.HandleFunc("POST /v1/workorders/{id}/decision", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		f.decisions = append(f.decisions, r.PathValue("id")+" "+string(b))
		w.WriteHeader(http.StatusAccepted)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, srv.URL
}

// demo runs scripts/console-demo.sh from the repo root with a clean credential environment.
func demo(t *testing.T, env []string, args ...string) (string, error) {
	t.Helper()
	for _, bin := range []string{"curl", "jq", "bash"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not installed", bin)
		}
	}
	cmd := exec.Command("scripts/console-demo.sh", args...)
	cmd.Dir = ".."
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "DEMO_GUARD_PORTS="}, env...)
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
	f, url := newFakeAPI(t, map[string]string{})
	out, err := demo(t, []string{"DEMO_API=" + url}, "submit", "2")
	require.NoError(t, err, out)
	require.Len(t, f.submitted, 2)
	// Recovery order first: the A3 dependency upgrade, so fake CI's single failure lands on it.
	require.Equal(t, "dependency-upgrade", f.submitted[0]["work_class"])
	require.Equal(t, "A3", f.submitted[0]["autonomy_level"])
	require.Equal(t, "feature", f.submitted[1]["work_class"])
	require.Contains(t, out, "SIMULATED")
	require.Contains(t, out, "Stop:")
}

func TestDecideOnlyDemoOrdersAwaitingHuman(t *testing.T) {
	// spec: S93-2
	year := currentYear(t)
	demoID := fmt.Sprintf("wo-%s-980001", year)
	realID := fmt.Sprintf("wo-%s-000124", year)
	f, url := newFakeAPI(t, map[string]string{demoID: "awaiting-human", realID: "awaiting-human", "wo-" + year + "-980002": "landed"})
	env := []string{"DEMO_API=" + url}

	// Submitting never decides: a waiting order stays waiting until the operator answers.
	_, err := demo(t, env, "submit", "2")
	require.NoError(t, err)
	require.Empty(t, f.decisions)

	out, err := demo(t, env, "decide", demoID, "approve")
	require.NoError(t, err, out)
	require.Len(t, f.decisions, 1)
	require.Contains(t, f.decisions[0], `"approve":true`)

	for _, id := range []string{realID, "wo-" + year + "-980002"} { // non-demo id; demo id not waiting
		out, err = demo(t, env, "decide", id, "approve")
		require.Error(t, err, out)
	}
	require.Len(t, f.decisions, 1)
}

func TestRefusesUnsafeEnvironmentBeforeSubmitting(t *testing.T) {
	// spec: S93-3
	f, url := newFakeAPI(t, map[string]string{})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	port := fmt.Sprint(listener.Addr().(*net.TCPAddr).Port)

	cases := map[string][]string{
		"non-loopback API":    {"DEMO_API=http://example.com:8080"},
		"https API":           {"DEMO_API=https://127.0.0.1:8080"},
		"look-alike host":     {"DEMO_API=http://127.0.0.1.evil.example:8080"},
		"github credential":   {"DEMO_API=" + url, "GITHUB_TOKEN=x"},
		"model credential":    {"DEMO_API=" + url, "ANTHROPIC_API_KEY=x"},
		"aws credential":      {"DEMO_API=" + url, "AWS_ACCESS_KEY_ID=x"},
		"real agent listener": {"DEMO_API=" + url, "DEMO_GUARD_PORTS=" + port},
	}
	for name, env := range cases {
		out, err := demo(t, env, "submit", "1")
		require.Error(t, err, name+": "+out)
		require.Contains(t, out, "refused", name)
	}
	require.Empty(t, f.submitted)
	require.Empty(t, f.decisions)
}

func TestRepeatKeepsPreviousAndStopsAtBound(t *testing.T) {
	// spec: S93-4
	year := currentYear(t)
	prev := fmt.Sprintf("wo-%s-980001", year)
	f, url := newFakeAPI(t, map[string]string{prev: "landed"})
	env := []string{"DEMO_API=" + url}

	out, err := demo(t, env, "submit", "2")
	require.NoError(t, err, out)
	out, err = demo(t, env, "submit", "1")
	require.NoError(t, err, out)
	got := ids(f)
	require.Equal(t, []string{
		fmt.Sprintf("wo-%s-980002", year), fmt.Sprintf("wo-%s-980003", year), fmt.Sprintf("wo-%s-980004", year),
	}, got)
	require.Equal(t, "landed", f.existing[prev], "previous demo data is untouched")

	for _, n := range []string{"0", "5", "x"} {
		out, err = demo(t, env, "submit", n)
		require.Error(t, err, n+": "+out)
	}
	require.Len(t, f.submitted, 3, "a refused count submits nothing")
	out, err = demo(t, env, "submit", "1")
	require.NoError(t, err, out)
	require.True(t, strings.Contains(out, "ids are never reused"), out)
}

func currentYear(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("date", "+%Y").Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
}
