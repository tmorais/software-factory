package api

// GET /v1/events (ADR-0015, P10-D06, spec docs/specs/40-sse-events.md): a read-only Server-Sent
// Events stream of Work Order changes. Each stream polls Store.List(Since=cursor), so it works with
// every store and when the writer runs in another process. It starts no goroutines of its own: the
// request goroutine does all the work and ends with the request context.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/tmorais/software-factory/internal/workorder"
)

// Defaults for the event stream; the Server fields of the same name override them.
const (
	DefaultEventsPoll           = time.Second
	DefaultEventsHeartbeat      = 15 * time.Second
	DefaultEventsMaxSubscribers = 32
	DefaultEventsMaxRows        = 1000
	eventsRetryMillis           = 3000
	eventsRetryAfterSeconds     = 5
)

// StatusEvent is the data of a `status` event: list-summary fields only. It carries no prompts,
// tool arguments, audit attributes or file contents.
type StatusEvent struct {
	ID        string                  `json:"id"`
	Repo      string                  `json:"repo"`
	WorkClass workorder.WorkClass     `json:"work_class"`
	Autonomy  workorder.AutonomyLevel `json:"autonomy_level"`
	Status    workorder.Status        `json:"status"`
	RunID     string                  `json:"run_id,omitempty"`
	UpdatedAt time.Time               `json:"updated_at"`
}

func durationOr(v, def time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return def
}

func (s *Server) eventsHandler(w http.ResponseWriter, r *http.Request) {
	f, err := parseFilter(r.URL.Query())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, problem{Error: err.Error()})
		return
	}
	// Only the filters apply to a stream; paging parameters are meaningless here.
	f.Since, f.Limit, f.After = time.Time{}, 0, nil

	var cursor workorder.ListCursor
	resume := r.Header.Get("Last-Event-ID")
	if resume != "" {
		c, err := decodeCursor(resume)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, problem{Error: "bad Last-Event-ID"})
			return
		}
		cursor = *c
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, problem{Error: "streaming unsupported"})
		return
	}

	maxStreams := s.EventsMaxSubscribers
	if maxStreams <= 0 {
		maxStreams = DefaultEventsMaxSubscribers
	}
	if n := s.eventSubs.Add(1); int(n) > maxStreams {
		s.eventSubs.Add(-1)
		w.Header().Set("Retry-After", strconv.Itoa(eventsRetryAfterSeconds))
		writeJSON(w, http.StatusServiceUnavailable, problem{Error: "too many event streams"})
		return
	}
	defer s.eventSubs.Add(-1)

	ctx := r.Context()
	if resume == "" {
		// Start at the newest stored change, read from the store (not this host's clock).
		newest, err := s.Store.List(ctx, workorder.ListFilter{Limit: 1})
		if err != nil {
			s.logf("events initial cursor", err)
			writeJSON(w, http.StatusInternalServerError, problem{Error: "store unavailable"})
			return
		}
		if len(newest) == 1 {
			cursor = workorder.ListCursor{UpdatedAt: newest[0].UpdatedAt, ID: newest[0].WorkOrder.ID}
		}
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "retry: %d\n: connected\n\n", eventsRetryMillis)
	flusher.Flush()

	poll := time.NewTicker(durationOr(s.EventsPoll, DefaultEventsPoll))
	defer poll.Stop()
	heartbeatEvery := durationOr(s.EventsHeartbeat, DefaultEventsHeartbeat)
	heartbeat := time.NewTimer(heartbeatEvery)
	defer heartbeat.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
			heartbeat.Reset(heartbeatEvery)
		case <-poll.C:
			recs, truncated, err := s.changesSince(ctx, f, cursor)
			if err != nil {
				s.logf("events poll", err)
				continue // transient: keep the stream, retry on the next tick
			}
			if len(recs) == 0 {
				continue
			}
			if truncated {
				if _, err := fmt.Fprint(w, "event: resync\ndata: {\"reason\":\"too many changes\"}\n\n"); err != nil {
					return
				}
			}
			for _, rec := range recs {
				data, _ := json.Marshal(StatusEvent{
					ID: rec.WorkOrder.ID, Repo: rec.WorkOrder.Target.Repo, WorkClass: rec.WorkOrder.WorkClass,
					Autonomy: rec.WorkOrder.AutonomyLevel, Status: rec.Status, RunID: rec.RunID, UpdatedAt: rec.UpdatedAt,
				})
				if _, err := fmt.Fprintf(w, "id: %s\nevent: status\ndata: %s\n\n", encodeCursor(rec), data); err != nil {
					return
				}
				cursor = workorder.ListCursor{UpdatedAt: rec.UpdatedAt, ID: rec.WorkOrder.ID}
			}
			flusher.Flush()
			if !heartbeat.Stop() {
				select {
				case <-heartbeat.C:
				default:
				}
			}
			heartbeat.Reset(heartbeatEvery)
		}
	}
}

// changesSince returns the records that changed strictly after cursor and match f, oldest first.
// When more than the row cap changed it returns only the newest record with truncated set: the
// client must refetch the list (resync).
func (s *Server) changesSince(ctx context.Context, f workorder.ListFilter, cursor workorder.ListCursor) (recs []workorder.Record, truncated bool, err error) {
	limit := s.EventsMaxRows
	if limit <= 0 {
		limit = DefaultEventsMaxRows
	}
	f.Since = cursor.UpdatedAt
	f.Limit = workorder.MaxListLimit
	var all []workorder.Record
	for {
		page, err := s.Store.List(ctx, f)
		if err != nil {
			return nil, false, err
		}
		for _, r := range page { // newest first
			if r.UpdatedAt.After(cursor.UpdatedAt) || (r.UpdatedAt.Equal(cursor.UpdatedAt) && r.WorkOrder.ID > cursor.ID) {
				all = append(all, r)
			}
		}
		if len(page) < workorder.MaxListLimit {
			break
		}
		if len(all) > limit {
			return all[:1], true, nil
		}
		last := page[len(page)-1]
		f.After = &workorder.ListCursor{UpdatedAt: last.UpdatedAt, ID: last.WorkOrder.ID}
	}
	if len(all) > limit {
		return all[:1], true, nil
	}
	slices.Reverse(all)
	return all, false, nil
}
