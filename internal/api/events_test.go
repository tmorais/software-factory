package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/workorder"
	"github.com/tmorais/software-factory/internal/workorder/storetest"
)

const eventWait = 3 * time.Second

// sseFrame is one blank-line-terminated block of an event stream.
type sseFrame struct{ id, event, data, comment, retry string }

type sseStream struct {
	resp   *http.Response
	frames chan sseFrame
	cancel context.CancelFunc
}

// openStream connects to /v1/events and parses frames on a helper goroutine until the body closes.
func openStream(t *testing.T, srv *httptest.Server, query, lastID string) *sseStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/v1/events"+query, nil)
	require.NoError(t, err)
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	st := &sseStream{resp: resp, frames: make(chan sseFrame, 64), cancel: cancel}
	t.Cleanup(func() { cancel(); _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		close(st.frames)
		return st
	}
	go func() {
		defer close(st.frames)
		sc := bufio.NewScanner(resp.Body)
		var f sseFrame
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if f != (sseFrame{}) {
					st.frames <- f
				}
				f = sseFrame{}
			case strings.HasPrefix(line, ":"):
				f.comment = strings.TrimSpace(line[1:])
			case strings.HasPrefix(line, "id: "):
				f.id = line[4:]
			case strings.HasPrefix(line, "event: "):
				f.event = line[7:]
			case strings.HasPrefix(line, "data: "):
				f.data = line[6:]
			case strings.HasPrefix(line, "retry: "):
				f.retry = line[7:]
			}
		}
	}()
	return st
}

func (s *sseStream) next(t *testing.T) sseFrame {
	t.Helper()
	select {
	case f, ok := <-s.frames:
		require.True(t, ok, "stream closed")
		return f
	case <-time.After(eventWait):
		require.FailNow(t, "timed out waiting for an event")
	}
	return sseFrame{}
}

// nextStatus skips comments and returns the next status/resync frame.
func (s *sseStream) nextEvent(t *testing.T) sseFrame {
	t.Helper()
	for {
		if f := s.next(t); f.event != "" {
			return f
		}
	}
}

func (s *sseStream) requireQuiet(t *testing.T, d time.Duration) {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case f := <-s.frames:
			require.Empty(t, f.event, "unexpected event %+v", f)
		case <-deadline:
			return
		}
	}
}

func eventsServer(t *testing.T, mut func(*Server)) (*httptest.Server, *Server, *workorder.MemoryStore) {
	t.Helper()
	s, _, st := newServer()
	s.EventsPoll = 10 * time.Millisecond
	s.EventsHeartbeat = time.Minute
	if mut != nil {
		mut(s)
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return srv, s, st
}

func seedWO(t *testing.T, st workorder.Store, id string, class workorder.WorkClass, repo string) {
	t.Helper()
	wo := storetest.Fixture(id)
	wo.WorkClass, wo.Target.Repo = class, repo
	_, err := st.Create(context.Background(), wo)
	require.NoError(t, err)
}

func TestEventsStatusChangePushed(t *testing.T) {
	// spec: S40-1
	srv, _, st := eventsServer(t, nil)
	stream := openStream(t, srv, "", "")
	seedWO(t, st, "wo-ev-1", workorder.ClassBugfix, "acme/widgets")
	require.NoError(t, st.SetStatus(context.Background(), "wo-ev-1", workorder.StatusRunning, "run-9"))

	var got StatusEvent
	for { // polls may coalesce: read until the newest state arrives
		f := stream.nextEvent(t)
		require.Equal(t, "status", f.event)
		require.NotEmpty(t, f.id)
		require.NoError(t, jsonUnmarshal(f.data, &got))
		if got.Status == workorder.StatusRunning {
			break
		}
	}
	require.Equal(t, StatusEvent{
		ID: "wo-ev-1", Repo: "acme/widgets", WorkClass: workorder.ClassBugfix, Autonomy: got.Autonomy,
		Status: workorder.StatusRunning, RunID: "run-9", UpdatedAt: got.UpdatedAt,
	}, got)
	require.False(t, got.UpdatedAt.IsZero())

	require.NoError(t, st.SetStatus(context.Background(), "wo-ev-1", workorder.StatusLanded, ""))
	for {
		f := stream.nextEvent(t)
		require.NoError(t, jsonUnmarshal(f.data, &got))
		if got.Status == workorder.StatusLanded {
			require.Equal(t, "run-9", got.RunID)
			return
		}
	}
}

func TestEventsInitialConnection(t *testing.T) {
	// spec: S40-2
	srv, _, st := eventsServer(t, nil)
	seedWO(t, st, "wo-old", workorder.ClassBugfix, "acme/widgets")

	stream := openStream(t, srv, "", "")
	require.Equal(t, "text/event-stream", stream.resp.Header.Get("Content-Type"))
	require.Equal(t, "no-cache", stream.resp.Header.Get("Cache-Control"))
	first := stream.next(t)
	require.Equal(t, "3000", first.retry)
	require.Equal(t, "connected", first.comment)
	stream.requireQuiet(t, 150*time.Millisecond) // existing records are not replayed

	seedWO(t, st, "wo-new", workorder.ClassBugfix, "acme/widgets")
	f := stream.nextEvent(t)
	require.Contains(t, f.data, `"id":"wo-new"`)
}

func TestEventsResume(t *testing.T) {
	// spec: S40-3
	t.Run("sends only changes after the cursor, oldest first", func(t *testing.T) {
		srv, _, st := eventsServer(t, nil)
		for _, id := range []string{"wo-r-a", "wo-r-b", "wo-r-c"} {
			seedWO(t, st, id, workorder.ClassBugfix, "acme/widgets")
		}
		a, err := st.Get(context.Background(), "wo-r-a")
		require.NoError(t, err)

		stream := openStream(t, srv, "", encodeCursor(a))
		var ids []string
		for range 2 {
			var ev StatusEvent
			require.NoError(t, jsonUnmarshal(stream.nextEvent(t).data, &ev))
			ids = append(ids, ev.ID)
		}
		require.Equal(t, []string{"wo-r-b", "wo-r-c"}, ids)
		stream.requireQuiet(t, 100*time.Millisecond)
	})

	t.Run("event ids round-trip as cursors", func(t *testing.T) {
		srv, _, st := eventsServer(t, nil)
		first := openStream(t, srv, "", "")
		seedWO(t, st, "wo-r-1", workorder.ClassBugfix, "acme/widgets")
		id := first.nextEvent(t).id
		first.cancel()

		seedWO(t, st, "wo-r-2", workorder.ClassBugfix, "acme/widgets")
		second := openStream(t, srv, "", id)
		var ev StatusEvent
		require.NoError(t, jsonUnmarshal(second.nextEvent(t).data, &ev))
		require.Equal(t, "wo-r-2", ev.ID)
	})

	t.Run("malformed Last-Event-ID is 400", func(t *testing.T) {
		srv, _, _ := eventsServer(t, nil)
		stream := openStream(t, srv, "", "%%%not-a-cursor")
		require.Equal(t, http.StatusBadRequest, stream.resp.StatusCode)
	})

	t.Run("more changes than the row cap sends resync", func(t *testing.T) {
		srv, _, st := eventsServer(t, func(s *Server) { s.EventsMaxRows = 2 })
		seedWO(t, st, "wo-r-0", workorder.ClassBugfix, "acme/widgets")
		z, err := st.Get(context.Background(), "wo-r-0")
		require.NoError(t, err)
		for _, id := range []string{"wo-r-x", "wo-r-y", "wo-r-z"} {
			seedWO(t, st, id, workorder.ClassBugfix, "acme/widgets")
		}
		stream := openStream(t, srv, "", encodeCursor(z))
		require.Equal(t, "resync", stream.nextEvent(t).event)
		f := stream.nextEvent(t) // continues from the newest
		require.Contains(t, f.data, `"id":"wo-r-z"`)
	})
}

func TestEventsHeartbeat(t *testing.T) {
	// spec: S40-4
	srv, _, _ := eventsServer(t, func(s *Server) { s.EventsHeartbeat = 30 * time.Millisecond })
	stream := openStream(t, srv, "", "")
	require.Equal(t, "connected", stream.next(t).comment)
	require.Equal(t, "keepalive", stream.next(t).comment)
	require.Equal(t, "keepalive", stream.next(t).comment)
}

func TestEventsDisconnectLeaksNothing(t *testing.T) {
	// spec: S40-5
	s, _, _ := newServer()
	s.EventsPoll, s.EventsHeartbeat = 5*time.Millisecond, 10*time.Millisecond
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	client := srv.Client()

	base := runtime.NumGoroutine()
	for range 10 {
		ctx, cancel := context.WithCancel(context.Background())
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/v1/events", nil)
		require.NoError(t, err)
		resp, err := client.Do(req)
		require.NoError(t, err)
		_, err = bufio.NewReader(resp.Body).ReadString('\n')
		require.NoError(t, err)
		cancel()
		_ = resp.Body.Close()
	}
	require.Eventually(t, func() bool {
		client.CloseIdleConnections()
		return s.eventSubs.Load() == 0 && runtime.NumGoroutine() <= base+2
	}, eventWait, 20*time.Millisecond, "goroutines %d, base %d, streams %d", runtime.NumGoroutine(), base, s.eventSubs.Load())
}

func TestEventsSubscriberLimit(t *testing.T) {
	// spec: S40-6
	srv, s, _ := eventsServer(t, func(s *Server) { s.EventsMaxSubscribers = 2 })
	a := openStream(t, srv, "", "")
	b := openStream(t, srv, "", "")
	require.Equal(t, "connected", a.next(t).comment)
	require.Equal(t, "connected", b.next(t).comment)

	over := openStream(t, srv, "", "")
	require.Equal(t, http.StatusServiceUnavailable, over.resp.StatusCode)
	require.Equal(t, "5", over.resp.Header.Get("Retry-After"))
	require.Equal(t, int32(2), s.eventSubs.Load())

	a.cancel()
	require.Eventually(t, func() bool { return s.eventSubs.Load() == 1 }, eventWait, 10*time.Millisecond)
	c := openStream(t, srv, "", "")
	require.Equal(t, http.StatusOK, c.resp.StatusCode)
}

func TestEventsFilters(t *testing.T) {
	// spec: S40-7
	for _, tc := range []struct {
		name, query string
		wantStatus  int
		wantIDs     []string
	}{
		{"class", "?class=bugfix", 200, []string{"wo-f-bug"}},
		{"repo", "?repo=acme/other", 200, []string{"wo-f-other"}},
		{"status", "?status=running", 200, nil}, // handled below: only the running one
		{"unknown status", "?status=bogus", 400, nil},
		{"unknown class", "?class=bogus", 400, nil},
		{"bad repo", "?repo=nope", 400, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, st := eventsServer(t, nil)
			stream := openStream(t, srv, tc.query, "")
			require.Equal(t, tc.wantStatus, stream.resp.StatusCode)
			if tc.wantStatus != 200 {
				return
			}
			seedWO(t, st, "wo-f-bug", workorder.ClassBugfix, "acme/widgets")
			seedWO(t, st, "wo-f-dep", workorder.ClassDependencyUpgrade, "acme/widgets")
			seedWO(t, st, "wo-f-other", workorder.ClassDependencyUpgrade, "acme/other")
			if tc.name == "status" {
				require.NoError(t, st.SetStatus(context.Background(), "wo-f-dep", workorder.StatusRunning, "r"))
				tc.wantIDs = []string{"wo-f-dep"}
			}
			seen := map[string]bool{}
			for range tc.wantIDs {
				var ev StatusEvent
				require.NoError(t, jsonUnmarshal(stream.nextEvent(t).data, &ev))
				seen[ev.ID] = true
			}
			for _, id := range tc.wantIDs {
				require.True(t, seen[id], id)
			}
			stream.requireQuiet(t, 150*time.Millisecond)
		})
	}
}

func TestEventsOverMemoryStore(t *testing.T) {
	// spec: S40-8 (Postgres: storetest "ListSinceSeesStatusChange" runs against pgstore in make test-pg)
	srv, _, st := eventsServer(t, nil)
	stream := openStream(t, srv, "", "")
	seedWO(t, st, "wo-mem", workorder.ClassBugfix, "acme/widgets")
	require.Contains(t, stream.nextEvent(t).data, `"id":"wo-mem"`)
}

func TestEventsCarryNoSensitiveFields(t *testing.T) {
	// spec: S40-9
	srv, _, st := eventsServer(t, nil)
	stream := openStream(t, srv, "", "")
	wo := storetest.Fixture("wo-secret")
	wo.WorkClass = workorder.ClassBugfix
	wo.IntentRef = "PLANTED-PROMPT do the thing with sk-ant-PLANTED"
	wo.Provenance.Principal = "PLANTED-PRINCIPAL"
	wo.Policy.ForbiddenPaths = []string{"PLANTED-PATH"}
	_, err := st.Create(context.Background(), wo)
	require.NoError(t, err)

	f := stream.nextEvent(t)
	require.NotContains(t, f.data, "PLANTED")
	require.NotContains(t, f.id, "PLANTED")
	require.NotContains(t, f.data, "intent")
	require.NotContains(t, f.data, "policy")
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }
