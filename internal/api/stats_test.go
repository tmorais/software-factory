package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

func TestParseWindow(t *testing.T) {
	for _, c := range []struct {
		in      string
		want    time.Duration
		wantErr bool
	}{
		{"", DefaultStatsWindow, false},
		{"90m", 90 * time.Minute, false},
		{"24h", 24 * time.Hour, false},
		{"7d", 7 * 24 * time.Hour, false},
		{"30d", MaxStatsWindow, false},
		{"31d", 0, true},
		{"721h", 0, true},
		{"30s", 0, true},
		{"0d", 0, true},
		{"-1h", 0, true},
		{"abc", 0, true},
		{"d", 0, true},
		{"1.5d", 0, true},
	} {
		got, err := parseWindow(c.in)
		if c.wantErr {
			require.Error(t, err, c.in)
			continue
		}
		require.NoError(t, err, c.in)
		require.Equal(t, c.want, got, c.in)
	}
}

func rec(id string, class workorder.WorkClass, st workorder.Status, created time.Time, took time.Duration) workorder.Record {
	return workorder.Record{
		WorkOrder: workorder.WorkOrder{ID: id, WorkClass: class, CreatedAt: created},
		Status:    st, UpdatedAt: created.Add(took),
	}
}

func TestComputeStats(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	t0 := now.Add(-5 * time.Hour)
	recs := []workorder.Record{
		rec("a", "bugfix", workorder.StatusLanded, t0, 10*time.Second),
		rec("b", "bugfix", workorder.StatusLanded, t0, 20*time.Second),
		rec("c", "bugfix", workorder.StatusFailed, t0, 30*time.Second),
		rec("d", "feature", workorder.StatusLanded, t0, 40*time.Second),
		rec("e", "feature", workorder.StatusRunning, t0, 50*time.Second), // not terminal
	}
	events := func(id string) ([]playbook.AuditEvent, error) {
		ev := []playbook.AuditEvent{{Type: "agent.completed", Attrs: map[string]string{"cost_usd": "1.25"}}}
		if id == "a" || id == "c" {
			ev = append(ev, playbook.AuditEvent{Type: "autofix.pushed"})
		}
		return ev, nil
	}

	t.Run("full", func(t *testing.T) {
		st := computeStats(recs, false, 24*time.Hour, now, events)
		require.Equal(t, 5, st.Total)
		require.Equal(t, map[string]int{"landed": 3, "failed": 1, "running": 1}, st.ByStatus)
		require.Equal(t, map[string]int{"bugfix": 3, "feature": 2}, st.ByWorkClass)
		require.Equal(t, 4, st.Terminal)
		require.InDelta(t, 0.75, *st.LandRate.Value, 1e-9)
		require.InDelta(t, 0.5, *st.AutoFix.Value, 1e-9)
		require.Equal(t, 4, st.AutoFix.Sample)
		require.InDelta(t, 20.0, *st.Duration.P50, 1e-9) // nearest rank: ceil(.5*4)=2nd of 10,20,30,40
		require.InDelta(t, 40.0, *st.Duration.P90, 1e-9)
		require.InDelta(t, 5.0, *st.Spend.AgentUSD, 1e-9)
		require.Equal(t, now.Add(-24*time.Hour), st.Since)
	})
	t.Run("empty", func(t *testing.T) {
		st := computeStats(nil, false, time.Hour, now, events)
		require.Zero(t, st.Total)
		require.Empty(t, st.ByStatus)
		for _, reason := range []string{st.LandRate.Reason, st.AutoFix.Reason, st.Duration.Reason, st.Spend.Reason} {
			require.NotEmpty(t, reason)
		}
		require.Nil(t, st.LandRate.Value)
		require.Nil(t, st.AutoFix.Value)
		require.Nil(t, st.Duration.P50)
		require.Nil(t, st.Spend.AgentUSD)
	})
	t.Run("no audit sink", func(t *testing.T) {
		st := computeStats(recs, false, time.Hour, now, nil)
		require.NotNil(t, st.LandRate.Value)
		require.Nil(t, st.AutoFix.Value)
		require.Nil(t, st.Spend.AgentUSD)
		require.Equal(t, "audit sink unavailable", st.Spend.Reason)
	})
	t.Run("missing created_at skips duration", func(t *testing.T) {
		r := rec("z", "bugfix", workorder.StatusLanded, time.Time{}, 0)
		st := computeStats([]workorder.Record{r}, true, time.Hour, now, nil)
		require.True(t, st.Truncated)
		require.Nil(t, st.Duration.P50)
		require.Equal(t, 0, st.Duration.Sample)
	})
}

func TestStatsEndpoint(t *testing.T) {
	s, _, _ := consoleServer(t)
	seed(t, s, "wo-1", "o/r", "bugfix")
	require.NoError(t, s.Store.SetStatus(t.Context(), "wo-1", workorder.StatusLanded, ""))
	seed(t, s, "wo-2", "o/r", "feature")
	h := s.Handler()

	rr := get(h, "/v1/stats?window=7d")
	require.Equal(t, http.StatusOK, rr.Code)
	var st Stats
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &st))
	require.Equal(t, "168h0m0s", st.Window)
	require.Equal(t, 2, st.Total)
	require.Equal(t, 1, st.ByStatus["landed"])
	require.Equal(t, 1, st.Terminal)
	require.InDelta(t, 1.0, *st.LandRate.Value, 1e-9)
	require.NotContains(t, rr.Body.String(), "wo-1")

	require.Equal(t, http.StatusOK, get(h, "/v1/stats").Code)
	for _, bad := range []string{"nope", "90d", "1s"} {
		require.Equal(t, http.StatusBadRequest, get(h, "/v1/stats?window="+bad).Code, bad)
	}
}

// spec: S44-2
func TestMetricsRouteOnlyWhenConfigured(t *testing.T) {
	s, _, _ := consoleServer(t)
	require.Equal(t, http.StatusNotFound, get(s.Handler(), "/metrics").Code)
	s.Metrics = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, httptest.NewRequest("GET", "/metrics", nil))
	require.Equal(t, "ok", rr.Body.String())
}
