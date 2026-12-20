package cicontainer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"

	"github.com/tmorais/software-factory/internal/lander"
	"github.com/tmorais/software-factory/internal/playbook"
)

// spec: S68-5
func TestContainerLandingChecks(t *testing.T) {
	for _, tc := range []struct{ name, verify, want string }{
		{"optional failed", "success", ""},
		{"required pending", "pending", "ChecksTimeout"},
		{"required failed", "failure", playbook.ChecksRedAfterUpdate},
		{"unknown evidence", "failure", "RequiredChecksUnknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			old := strings.Repeat("a", 40)
			sha := f.commit(t, "requests==2.32.3\n")
			f.workflows = 1
			f.ci.ChecksTimeout = 40 * time.Millisecond
			f.runs = func(int) []map[string]string {
				verify := map[string]string{"name": "verify", "node_id": "verify", "status": "completed", "conclusion": tc.verify}
				if tc.verify == "pending" {
					verify["status"] = "in_progress"
					delete(verify, "conclusion")
				}
				return []map[string]string{verify, {"name": "docs", "node_id": "docs", "status": "completed", "conclusion": "failure"}}
			}
			var updated, merged atomic.Bool
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				out := json.NewEncoder(w)
				switch {
				case strings.HasSuffix(r.URL.Path, "/pulls/1"):
					head := old
					if updated.Load() {
						head = sha
					}
					_ = out.Encode(map[string]any{"number": 1, "state": "open", "head": map[string]string{"sha": head}, "base": map[string]string{"ref": "main"}})
				case strings.Contains(r.URL.Path, "/compare/"):
					_ = out.Encode(map[string]int{"behind_by": 1})
				case strings.HasSuffix(r.URL.Path, "/update-branch"):
					updated.Store(true)
					w.WriteHeader(202)
				case strings.HasSuffix(r.URL.Path, "/merge"):
					merged.Store(true)
					_ = out.Encode(map[string]any{"merged": true, "sha": "landed"})
				default:
					http.NotFound(w, r)
				}
			}))
			defer api.Close()
			f.lookup = func(w http.ResponseWriter, r *http.Request) {
				if tc.name == "unknown evidence" {
					_ = json.NewEncoder(w).Encode(map[string]any{"errors": []string{"denied"}})
					return
				}
				var q struct {
					Variables struct {
						IDs []string
						PR  int
					}
				}
				if json.NewDecoder(r.Body).Decode(&q) != nil || q.Variables.PR != 1 {
					http.Error(w, "bad query", 400)
					return
				}
				var nodes []any
				for _, id := range q.Variables.IDs {
					nodes = append(nodes, map[string]any{"id": id, "name": id, "status": "COMPLETED", "conclusion": "FAILURE", "isRequired": id == "verify", "checkSuite": map[string]any{"commit": map[string]string{"oid": sha}}})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"nodes": nodes}})
			}
			l := lander.Lander{CI: f.ci, GitHubAPI: api.URL, Tokens: f.ci.Tokens, Locker: &lander.MemLocker{}, PollEvery: time.Millisecond, Heartbeat: func(context.Context) {}}
			res, err := l.Land(context.Background(), playbook.LandRequest{WorkOrder: wo(), HeadSHA: old, PRNumber: 1})
			require.Len(t, f.runnerRq, 1)
			require.Equal(t, sha, f.runnerRq[0]["head_sha"])
			if tc.want == "" {
				require.NoError(t, err)
				require.True(t, merged.Load())
				require.Equal(t, sha, res.LandedSHA)
				return
			}
			require.False(t, merged.Load())
			var ae *temporal.ApplicationError
			require.ErrorAs(t, err, &ae)
			require.Equal(t, tc.want, ae.Type())
			if tc.want == playbook.ChecksRedAfterUpdate {
				var ch playbook.ChecksResult
				require.NoError(t, ae.Details(&ch))
				require.Equal(t, sha, ch.HeadSHA)
				require.Equal(t, []string{"gh:verify"}, ch.Failures)
			}
		})
	}
}
