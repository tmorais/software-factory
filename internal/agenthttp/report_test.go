package agenthttp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

// spec: S67-3
func TestTerminalCommentRetry(t *testing.T) {
	posts := 0
	state := "open"
	var saved map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /repos/org/repo/pulls/42":
			json.NewEncoder(w).Encode(map[string]string{"state": state})
		case "GET /repos/org/repo/issues/42/comments":
			if r.URL.Query().Get("page") == "1" {
				json.NewEncoder(w).Encode(make([]struct{}, 100))
				return
			}
			var page []map[string]string
			if saved != nil {
				page = append(page, saved)
			}
			json.NewEncoder(w).Encode(page)
		case "POST /repos/org/repo/issues/42/comments":
			posts++
			if err := json.NewDecoder(r.Body).Decode(&saved); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusBadGateway)
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	runner := Runner{Tokens: forge.StaticToken("fake"), GitHubAPI: server.URL}
	m := playbook.TerminalReport{Repo: "org/repo", PRNumber: 42, RunID: "run1", Status: workorder.StatusFailed, Reason: "checks red"}
	require.Error(t, runner.ReportTerminal(t.Context(), m))
	require.NoError(t, runner.ReportTerminal(t.Context(), m))
	require.Contains(t, saved["body"], "**failed**\n\n    checks red")
	state = "closed"
	m.RunID = "run2"
	require.NoError(t, runner.ReportTerminal(t.Context(), m))
	require.Equal(t, 1, posts)
}
