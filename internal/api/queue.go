package api

import (
	"net/http"
	"regexp"

	"github.com/tmorais/software-factory/internal/queueview"
)

// repoParam is owner/name as GitHub spells it.
var repoParam = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}/[A-Za-z0-9._-]{1,100}$`)

// queueMetrics points at the existing landing histograms (ADR-0004); history is not recomputed here.
var queueMetrics = map[string]string{
	"endpoint":      "/metrics",
	"slot_wait":     "factory_lander_slot_wait_seconds",
	"land_duration": "factory_lander_land_duration_seconds",
}

type queueResponse struct {
	Available bool `json:"available"`
	queueview.Snapshot
	Metrics map[string]string `json:"metrics"`
}

// queueHandler serves GET /v1/queue[?repo=owner/name]: a read-only view of the landing queue
// (ADR-0015). Without a tracking lander in this process it answers available:false.
func (s *Server) queueHandler(w http.ResponseWriter, r *http.Request) {
	repo := r.URL.Query().Get("repo")
	if repo != "" && !repoParam.MatchString(repo) {
		writeJSON(w, http.StatusBadRequest, problem{Error: "repo must be owner/name"})
		return
	}
	resp := queueResponse{Metrics: queueMetrics}
	if s.Queue == nil {
		resp.Snapshot = queueview.Snapshot{Scope: queueview.Scope, AsOf: s.clock().UTC(), Repos: []queueview.RepoQueue{}}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	resp.Available, resp.Snapshot = true, s.Queue.Queue(r.Context(), repo)
	writeJSON(w, http.StatusOK, resp)
}

// queueRef is a Work Order's own place in a queue, on its read model.
type queueRef struct {
	Repo string `json:"repo"`
	queueview.Entry
}

func (s *Server) queueFor(r *http.Request, id string) *queueRef {
	if s.Queue == nil {
		return nil
	}
	repo, e, ok := s.Queue.Position(r.Context(), id)
	if !ok {
		return nil
	}
	return &queueRef{Repo: repo, Entry: e}
}
