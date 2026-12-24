package agenthttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tmorais/software-factory/internal/cicontainer"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
)

type hybridTargetSwitch struct {
	killswitch.Static
	remaining  int
	unreadable bool
}

func (s *hybridTargetSwitch) KilledForRepo(ctx context.Context, repo string) (bool, string, error) {
	s.remaining--
	if s.remaining == 0 {
		if s.unreadable {
			return false, "", errors.New("flag unavailable")
		}
		s.SelfHosting = true
	}
	return s.Static.KilledForRepo(ctx, repo)
}

// spec: S71-7
// spec: S87-1, S87-2
// spec: S315-5
func TestHybrid(t *testing.T) {
	for _, tc := range []struct {
		name        string
		spent, cost float64
		stages      []string
	}{
		{"success", 0, 2, []string{"plan", "implement", "verify", "review"}},
		{"blocked", 0, 2, []string{"plan", "implement", "verify", "review"}},
		{"failed verification", 0, 1, []string{"plan", "implement", "verify"}},
		{"budget", 4.5, 1, []string{"plan"}},
		{"local cost uses up review budget", 3, 2, []string{"plan", "implement", "verify"}}, // spec: S222-5
		{"killed", 0, 0, nil},
		{"stop planning", 0, 0, nil},
		{"stop implementation", 0, 1, []string{"plan"}},
		{"stop verification", 0, 1, []string{"plan", "implement"}},
		{"stop review", 0, 1, []string{"plan", "implement", "verify"}},
		{"stop push", 0, 2, []string{"plan", "implement", "verify", "review"}},
		{"unreadable", 0, 1, []string{"plan"}},
		{"invalid", 0, 1, []string{"plan", "implement"}},
		{"refused plan", 0, 0.25, []string{"plan"}},                                                    // spec: S315-5
		{"refused implement", 0, 1.25, []string{"plan", "implement"}},                                  // spec: S315-5
		{"refused review", 0, 1.75, []string{"plan", "implement", "verify", "review"}},                 // spec: S315-5
		{"refused plan without summary", 0, 0.25, []string{"plan"}},                                    // spec: S315-5
		{"refused implement without summary", 0, 1.25, []string{"plan", "implement"}},                  // spec: S315-5
		{"refused review without summary", 0, 1.75, []string{"plan", "implement", "verify", "review"}}, // spec: S315-5
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			// The role that answers "refused" (at cost 0.25) and the error it must cause.
			refused := map[string]struct{ role, summary, errType string }{
				"refused plan":                      {"plan", "APPROVE", "AgentNotCompleted"},
				"refused implement":                 {"implement", "done", "AgentNotCompleted"},
				"refused review":                    {"review", "APPROVE", "AgentNotCompleted"},
				"refused plan without summary":      {"plan", "", "InvalidHybridResponse"},
				"refused implement without summary": {"implement", "", "InvalidHybridResponse"},
				"refused review without summary":    {"review", "", "InvalidHybridResponse"},
			}[tc.name]
			var stages []string
			var writerPath string
			change := "requests==2.32.3\n"
			serve := func(fn func(http.ResponseWriter, map[string]any)) string {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var p map[string]any
					require.NoError(t, json.NewDecoder(r.Body).Decode(&p))
					fn(w, p)
				}))
				t.Cleanup(srv.Close)
				return srv.URL
			}
			reply := func(w http.ResponseWriter, role, summary, model string, cost float64) {
				status := "completed"
				if role == refused.role {
					status, summary, cost = "refused", refused.summary, 0.25
				}
				_ = json.NewEncoder(w).Encode(agentResponse{Role: role, WorkOrderID: wo().ID, Status: status, CostUSD: cost, Model: model, Summary: summary})
			}
			frontier := serve(func(w http.ResponseWriter, p map[string]any) {
				role := p["role"].(string)
				stages = append(stages, role)
				require.NotContains(t, p, "workspace")
				require.NotContains(t, p, "work_order")
				require.NotContains(t, p["task"], "raw log")
				if role == "plan" {
					reply(w, role, "pin requests", "anthropic/test", 1)
					return
				}
				require.Contains(t, p["task"], "+"+change[:len(change)-1])
				require.NoError(t, os.WriteFile(writerPath, []byte("late edit"), 0644))
				verdict := "APPROVE"
				if tc.name == "blocked" {
					verdict = "CHANGES_REQUESTED"
				}
				reply(w, role, verdict, "anthropic/test", 1)
			})
			f.agent = func(w http.ResponseWriter, p map[string]any) {
				stages = append(stages, p["role"].(string))
				require.Contains(t, p["task"], "pin requests")
				writerPath = filepath.Join(p["workspace"].(string), "requirements.txt")
				require.NoError(t, os.WriteFile(writerPath, []byte(change), 0644))
				if tc.name == "invalid" {
					_, _ = w.Write([]byte("{}"))
					return
				}
				local := 0.0
				if tc.name == "local cost uses up review budget" {
					local = 1
				}
				if refused.role == "review" {
					local = 0.5
				}
				reply(w, "implement", "done", "ollama/test", local)
			}
			ci := serve(func(w http.ResponseWriter, p map[string]any) {
				stages = append(stages, "verify")
				require.Equal(t, wo().Plan.VerificationCommand, p["verification_command"])
				data, err := os.ReadFile(filepath.Join(p["dir"].(string), "requirements.txt"))
				require.NoError(t, err)
				require.Equal(t, change, string(data))
				_ = json.NewEncoder(w).Encode(map[string]any{"passed": tc.name != "failed verification", "exit_code": 0})
			})
			f.runner.Hybrid = &Hybrid{FrontierURL: frontier, CI: &cicontainer.CI{CIRoot: t.TempDir(), RunnerURL: ci}}
			f.runner.Kill = killswitch.Static{Global: tc.name == "killed"}
			if strings.HasPrefix(tc.name, "stop ") || tc.name == "unreadable" {
				f.runner.Kill = &hybridTargetSwitch{Static: killswitch.Static{SelfRepo: wo().Target.Repo}, remaining: len(tc.stages) + 1, unreadable: tc.name == "unreadable"}
			}
			res, err := f.runner.Run(context.Background(), playbook.AgentRequest{WorkOrder: wo(), SpentUSD: tc.spent})
			require.Equal(t, tc.stages, stages)
			if tc.name != "success" {
				require.Error(t, err)
				cost, ok := attemptCost(t, err)
				require.True(t, ok)
				require.Equal(t, tc.cost, cost.CostUSD)
				if refused.errType != "" {
					require.True(t, cost.Known)
					require.Equal(t, refused.errType, nonRetryableType(err), err.Error())
				}
				require.Empty(t, f.ghCalls)
				require.Empty(t, sh(t, filepath.Dir(f.remote), "git", "--git-dir="+f.remote, "branch", "--list", "factory/*"))
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.cost, res.CostUSD)
			require.Equal(t, "requests==2.32.3", sh(t, filepath.Dir(f.remote), "git", "--git-dir="+f.remote, "show", res.HeadSHA+":requirements.txt"))
			stages = nil
			change = "requests==2.32.4\n"
			fixed, err := f.runner.AutoFix(context.Background(), playbook.AutoFixRequest{Agent: res, WorkOrder: wo(), SpentUSD: res.CostUSD, Checks: playbook.ChecksResult{Details: "raw log"}})
			require.NoError(t, err)
			require.Equal(t, tc.stages, stages)
			require.NotEqual(t, res.HeadSHA, fixed.HeadSHA)
			stages = nil
			f.runner.Kill = &hybridTargetSwitch{Static: killswitch.Static{SelfRepo: wo().Target.Repo}, remaining: 2}
			_, err = f.runner.AutoFix(context.Background(), playbook.AutoFixRequest{Agent: fixed, WorkOrder: wo(), SpentUSD: fixed.CostUSD, Checks: playbook.ChecksResult{Details: "raw log"}})
			require.ErrorContains(t, err, killswitch.SelfHostingFlag)
			require.Equal(t, []string{"plan"}, stages)
			require.Equal(t, fixed.HeadSHA, sh(t, filepath.Dir(f.remote), "git", "--git-dir="+f.remote, "rev-parse", fixed.Branch))
		})
	}
}

// spec: S65-9
func TestHybridScreensBeforeReview(t *testing.T) {
	for _, attempt := range []string{"initial", "auto-fix"} {
		for _, kind := range []string{"secret", "forbidden-path", "removed-secret", "secret-name"} {
			t.Run(attempt+"/"+kind, func(t *testing.T) {
				f := newFixture(t)
				if kind == "removed-secret" {
					seed := filepath.Join(filepath.Dir(f.remote), "seed")
					write(t, seed, "key.txt", fakeGHToken+"\n")
					sh(t, seed, "git", "add", "key.txt")
					sh(t, seed, "git", "commit", "-m", "fixture")
					sh(t, seed, "git", "push", f.remote, "main")
				}
				a := &auditRec{}
				f.runner.Audit = a
				w := wo()
				w.Policy.ForbiddenPaths = []string{"policies/**"}
				ctx := context.Background()
				var first playbook.AgentResult
				if attempt == "auto-fix" {
					var err error
					first, err = f.runner.Run(ctx, playbook.AgentRequest{WorkOrder: w})
					require.NoError(t, err)
				}
				reply := func(rw http.ResponseWriter, role, model string) {
					_ = json.NewEncoder(rw).Encode(agentResponse{Role: role, WorkOrderID: w.ID, Status: "completed", CostUSD: 0.25, Model: model, Summary: "pin requests"})
				}
				frontier := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
					var p map[string]any
					if err := json.NewDecoder(req.Body).Decode(&p); err != nil || p["role"] != "plan" {
						t.Error("unexpected frontier review or CI call")
						http.Error(rw, "blocked", 400)
						return
					}
					reply(rw, "plan", "anthropic/test")
				}))
				defer frontier.Close()
				f.runner.Hybrid = &Hybrid{FrontierURL: frontier.URL, CI: &cicontainer.CI{CIRoot: t.TempDir(), RunnerURL: frontier.URL}}
				f.agent = func(rw http.ResponseWriter, p map[string]any) {
					ws := p["workspace"].(string)
					switch kind {
					case "secret":
						write(t, ws, "key.txt", "++ "+fakeGHToken+"\n")
					case "forbidden-path":
						write(t, ws, "policies/new.cedar", "x\n")
					case "secret-name":
						write(t, ws, "policies/"+fakeGHToken, "x\n")
					case "removed-secret":
						require.NoError(t, os.Remove(filepath.Join(ws, "key.txt")))
					}
					reply(rw, "implement", "ollama/test")
				}
				var err error
				if attempt == "auto-fix" {
					_, err = f.runner.AutoFix(ctx, playbook.AutoFixRequest{WorkOrder: w, Agent: first, Attempt: 1})
					require.Equal(t, first.HeadSHA, remoteHead(t, f, first.Branch))
				} else {
					_, err = f.runner.Run(ctx, playbook.AgentRequest{WorkOrder: w})
					require.False(t, remoteHasBranch(f, "factory/"+w.ID))
				}
				require.Equal(t, ErrTypePrePush, nonRetryableType(err), "%v", err)
				require.NotContains(t, err.Error(), fakeGHToken)
				require.Len(t, a.events, 1)
				b, e := json.Marshal(a.events)
				require.NoError(t, e)
				require.NotContains(t, string(b), fakeGHToken)
				cost, ok := attemptCost(t, err)
				require.True(t, ok)
				require.Equal(t, 0.5, cost.CostUSD)
			})
		}
	}
}
