package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/queueview"
	"github.com/tmorais/software-factory/internal/workorder"
)

type queueBody struct {
	Available bool                  `json:"available"`
	Scope     string                `json:"scope"`
	Repos     []queueview.RepoQueue `json:"repos"`
	Truncated bool                  `json:"truncated"`
	Metrics   map[string]string     `json:"metrics"`
}

func queueServer(t *testing.T) (*Server, *queueview.Tracker) {
	t.Helper()
	s, _, _ := consoleServer(t)
	k := queueview.NewTracker()
	s.Queue = k
	return s, k
}

func decodeQueue(t *testing.T, w interface {
	Result() *http.Response
}) queueBody {
	t.Helper()
	var b queueBody
	require.NoError(t, json.NewDecoder(w.Result().Body).Decode(&b))
	return b
}

// spec: S43-1
func TestQueueEndpointListsHolderAndWaiters(t *testing.T) {
	s, k := queueServer(t)
	k.Acquired(k.Enter("o/r", "WO-1", 7))
	k.Enter("o/r", "WO-2", 8)
	k.Enter("o/r", "WO-3", 9)
	time.Sleep(3 * time.Millisecond)

	w := get(s.Handler(), "/v1/queue?repo=o/r")
	require.Equal(t, http.StatusOK, w.Code)
	b := decodeQueue(t, w)
	require.True(t, b.Available)
	require.Equal(t, "process", b.Scope)
	require.Len(t, b.Repos, 1)
	rq := b.Repos[0]
	require.Equal(t, "WO-1", rq.Holder.WorkOrderID)
	require.Equal(t, 7, rq.Holder.PR)
	require.Equal(t, 2, rq.WaitingTotal)
	require.Equal(t, "WO-2", rq.Waiting[0].WorkOrderID)
	require.Equal(t, 1, rq.Waiting[0].Position)
	require.Equal(t, 2, rq.Waiting[1].Position)
	require.Positive(t, rq.Waiting[0].WaitMS)
}

// spec: S43-2
func TestWorkOrderReadModelCarriesQueuePosition(t *testing.T) {
	s, k := queueServer(t)
	for _, id := range []string{"wo-1", "wo-2", "wo-3", "wo-4"} {
		seed(t, s, id, "acme/one", workorder.ClassBugfix)
	}
	k.Acquired(k.Enter("acme/one", "wo-1", 1))
	k.Enter("acme/one", "wo-2", 2)
	k.Enter("acme/one", "wo-3", 3)

	for _, c := range []struct {
		id, state string
		position  int
	}{{"wo-1", "landing", 0}, {"wo-3", "waiting", 2}} {
		w := get(s.Handler(), "/v1/workorders/"+c.id)
		require.Equal(t, http.StatusOK, w.Code)
		var body struct {
			Queue *queueRef `json:"queue"`
		}
		require.NoError(t, json.NewDecoder(w.Result().Body).Decode(&body))
		require.NotNil(t, body.Queue, c.id)
		require.Equal(t, "acme/one", body.Queue.Repo)
		require.Equal(t, c.state, body.Queue.State)
		require.Equal(t, c.position, body.Queue.Position)
	}

	w := get(s.Handler(), "/v1/workorders/wo-4") // exists, not queued
	require.NotContains(t, w.Body.String(), `"queue"`)
}

// spec: S43-3
func TestQueueEndpointEmpty(t *testing.T) {
	s, _ := queueServer(t)
	b := decodeQueue(t, get(s.Handler(), "/v1/queue"))
	require.True(t, b.Available)
	require.Empty(t, b.Repos)

	w := get(s.Handler(), "/v1/queue?repo=o/r")
	require.Contains(t, w.Body.String(), `"waiting":[]`)
	b = decodeQueue(t, w)
	require.Len(t, b.Repos, 1)
	require.Nil(t, b.Repos[0].Holder)
}

// spec: S43-4
func TestQueueEndpointReposIndependent(t *testing.T) {
	s, k := queueServer(t)
	k.Acquired(k.Enter("o/a", "A-1", 1))
	k.Enter("o/a", "A-2", 2)
	k.Acquired(k.Enter("o/b", "B-1", 1))

	b := decodeQueue(t, get(s.Handler(), "/v1/queue"))
	require.Len(t, b.Repos, 2)
	require.Equal(t, []string{"o/a", "o/b"}, []string{b.Repos[0].Repo, b.Repos[1].Repo})
	require.Equal(t, 0, b.Repos[1].WaitingTotal)
	only := decodeQueue(t, get(s.Handler(), "/v1/queue?repo=o/b"))
	require.Len(t, only.Repos, 1)
	require.Equal(t, "B-1", only.Repos[0].Holder.WorkOrderID)
}

// spec: S43-6
func TestQueueUnavailableWithoutTrackingLander(t *testing.T) {
	s, _, _ := consoleServer(t) // no Queue: -lander=fake or an API-only factoryd
	w := get(s.Handler(), "/v1/queue")
	require.Equal(t, http.StatusOK, w.Code)
	b := decodeQueue(t, w)
	require.False(t, b.Available)
	require.Equal(t, "process", b.Scope)
	require.Empty(t, b.Repos)
	require.Contains(t, w.Body.String(), `"repos":[]`)
}

// spec: S43-7
func TestQueuePointsAtExistingMetricsAndComputesNoHistory(t *testing.T) {
	s, k := queueServer(t)
	k.Enter("o/r", "WO-1", 1)
	w := get(s.Handler(), "/v1/queue")
	b := decodeQueue(t, w)
	require.Equal(t, "/metrics", b.Metrics["endpoint"])
	require.Equal(t, "factory_lander_slot_wait_seconds", b.Metrics["slot_wait"])
	require.Equal(t, "factory_lander_land_duration_seconds", b.Metrics["land_duration"])

	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &raw))
	for k := range raw {
		require.NotContains(t, []string{"p50", "p90", "p99", "avg", "average", "history"}, k)
	}
}

// spec: S43-8
func TestQueueIsReadOnly(t *testing.T) {
	s, k := queueServer(t)
	k.Enter("o/r", "WO-1", 1)
	for _, m := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		w := do(s.Handler(), m, "/v1/queue?repo=o/r", []byte(`{}`))
		require.Equal(t, http.StatusMethodNotAllowed, w.Code, m)
	}
	require.Equal(t, 1, k.Queue(t.Context(), "o/r").Repos[0].WaitingTotal)
}

// spec: S43-9
func TestQueueEndpointBoundsAndValidation(t *testing.T) {
	s, k := queueServer(t)
	for i := 0; i < queueview.MaxWaiting+5; i++ {
		k.Enter("o/r", "W", i)
	}
	b := decodeQueue(t, get(s.Handler(), "/v1/queue?repo=o/r"))
	require.Len(t, b.Repos[0].Waiting, queueview.MaxWaiting)
	require.True(t, b.Repos[0].Truncated)
	require.Equal(t, queueview.MaxWaiting+5, b.Repos[0].WaitingTotal)

	for _, bad := range []string{"noslash", "a/b/c", "a%20b/c", "/x", "x/"} {
		w := get(s.Handler(), "/v1/queue?repo="+bad)
		require.Equal(t, http.StatusBadRequest, w.Code, bad)
	}
}
