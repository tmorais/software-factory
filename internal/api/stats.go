package api

// GET /v1/stats (ADR-0015, P10-D06): read-only aggregates over the Work Order store and the audit
// sink. Everything is derived from data the control plane already has; a figure that cannot be
// derived is null with a reason beside it, never a guess. No Work Order IDs, prompts or tool
// arguments appear in the response.

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

// Bounds on the work one /v1/stats call may do.
const (
	DefaultStatsWindow = 24 * time.Hour
	MaxStatsWindow     = 30 * 24 * time.Hour
	MinStatsWindow     = time.Minute
	// MaxStatsRows caps rows read from the store (pages of workorder.MaxListLimit, newest first).
	MaxStatsRows = 1000
	// MaxAuditSample caps audit reads: the newest terminal Work Orders only.
	MaxAuditSample = 100
)

// Stats is the response of GET /v1/stats.
//
// Scope: Work Orders whose last update falls inside the window. Status counts are the current
// status of those records. "Terminal" means landed, halted, failed, rejected or shadow-completed.
type Stats struct {
	Window string    `json:"window"`
	Since  time.Time `json:"since"`
	Until  time.Time `json:"until"`
	// Total is the number of Work Orders counted; Truncated is true when MaxStatsRows cut the
	// scan, in which case every figure covers only the newest rows.
	Total     int  `json:"total"`
	Truncated bool `json:"truncated"`

	ByStatus    map[string]int `json:"by_status"`
	ByWorkClass map[string]int `json:"by_work_class"`
	Terminal    int            `json:"terminal"`

	// LandRate is landed / terminal (0..1).
	LandRate Rate `json:"land_rate"`
	// AutoFix is the share of sampled terminal Work Orders with at least one autofix.pushed audit event.
	AutoFix Rate `json:"auto_fix_rate"`
	// Duration is created_at to the last status update of terminal Work Orders, in seconds
	// (nearest-rank percentiles).
	Duration Durations `json:"duration_seconds"`
	// Spend sums cost_usd of agent.completed audit events over the sample. Auto-fix attempts
	// do not record a cost in the audit trail, so this is the agent step only (a lower bound).
	Spend Spend `json:"spend"`
}

// Rate is a ratio with the sample it was computed over; Value is null when undefined.
type Rate struct {
	Value  *float64 `json:"value"`
	Sample int      `json:"sample"`
	Reason string   `json:"reason,omitempty"`
}

// Durations holds percentiles in seconds; null when there are no samples.
type Durations struct {
	P50    *float64 `json:"p50"`
	P90    *float64 `json:"p90"`
	Sample int      `json:"sample"`
	Reason string   `json:"reason,omitempty"`
}

// Spend is the recorded agent cost in USD; null when the audit trail is unavailable.
type Spend struct {
	AgentUSD *float64 `json:"agent_usd"`
	Sample   int      `json:"sample"`
	Reason   string   `json:"reason,omitempty"`
}

type badWindow string

func (e badWindow) Error() string { return string(e) }

// parseWindow accepts a Go duration ("90m", "36h") or whole days ("7d"). Empty means the default.
func parseWindow(v string) (time.Duration, error) {
	if v == "" {
		return DefaultStatsWindow, nil
	}
	var d time.Duration
	if days, ok := strings.CutSuffix(v, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n <= 0 || n > int(MaxStatsWindow/(24*time.Hour)) {
			return 0, badWindow("window must be a duration like 90m, 24h or 7d")
		}
		d = time.Duration(n) * 24 * time.Hour
	} else {
		var err error
		if d, err = time.ParseDuration(v); err != nil {
			return 0, badWindow("window must be a duration like 90m, 24h or 7d")
		}
	}
	if d < MinStatsWindow || d > MaxStatsWindow {
		return 0, badWindow(fmt.Sprintf("window must be between %s and %s", MinStatsWindow, MaxStatsWindow))
	}
	return d, nil
}

// stats is the stats read model: one bounded scan of the store, then a bounded audit sample.
func (s *Server) stats(ctx context.Context, window time.Duration) (Stats, error) {
	now := s.clock()
	f := workorder.ListFilter{Since: now.Add(-window), Limit: workorder.MaxListLimit}
	var recs []workorder.Record
	truncated := false
	for {
		page, err := s.Store.List(ctx, f)
		if err != nil {
			return Stats{}, err
		}
		recs = append(recs, page...)
		if len(page) < workorder.MaxListLimit {
			break
		}
		if len(recs) >= MaxStatsRows {
			truncated = true
			break
		}
		last := page[len(page)-1]
		f.After = &workorder.ListCursor{UpdatedAt: last.UpdatedAt, ID: last.WorkOrder.ID}
	}
	var events func(string) ([]playbook.AuditEvent, error)
	if s.Audit != nil {
		events = func(id string) ([]playbook.AuditEvent, error) { return s.Audit.EventsFor(ctx, id) }
	}
	return computeStats(recs, truncated, window, now, events), nil
}

func (s *Server) clock() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// computeStats is pure over its inputs so the math is table-testable. recs must be newest first.
func computeStats(recs []workorder.Record, truncated bool, window time.Duration, now time.Time,
	events func(id string) ([]playbook.AuditEvent, error)) Stats {
	st := Stats{
		Window: window.String(), Since: now.Add(-window), Until: now, Total: len(recs), Truncated: truncated,
		ByStatus: map[string]int{}, ByWorkClass: map[string]int{},
	}
	var terminal []workorder.Record
	var landed int
	var durs []float64
	for _, r := range recs {
		st.ByStatus[string(r.Status)]++
		st.ByWorkClass[string(r.WorkOrder.WorkClass)]++
		if !r.Status.Terminal() {
			continue
		}
		terminal = append(terminal, r)
		if r.Status == workorder.StatusLanded {
			landed++
		}
		if c := r.WorkOrder.CreatedAt; !c.IsZero() && !r.UpdatedAt.Before(c) {
			durs = append(durs, r.UpdatedAt.Sub(c).Seconds())
		}
	}
	st.Terminal = len(terminal)

	st.LandRate = Rate{Sample: st.Terminal}
	if st.Terminal == 0 {
		st.LandRate.Reason = "no terminal Work Orders in window"
	} else {
		v := float64(landed) / float64(st.Terminal)
		st.LandRate.Value = &v
	}

	st.Duration = Durations{Sample: len(durs)}
	if len(durs) == 0 {
		st.Duration.Reason = "no terminal Work Orders with a creation time in window"
	} else {
		sort.Float64s(durs)
		p50, p90 := percentile(durs, 0.5), percentile(durs, 0.9)
		st.Duration.P50, st.Duration.P90 = &p50, &p90
	}

	switch {
	case events == nil:
		st.AutoFix.Reason, st.Spend.Reason = "audit sink unavailable", "audit sink unavailable"
	case len(terminal) == 0:
		st.AutoFix.Reason, st.Spend.Reason = "no terminal Work Orders in window", "no terminal Work Orders in window"
	default:
		sample := terminal
		if len(sample) > MaxAuditSample {
			sample = sample[:MaxAuditSample]
		}
		var read, fixed int
		var usd float64
		for _, r := range sample {
			evs, err := events(r.WorkOrder.ID)
			if err != nil {
				continue
			}
			read++
			did := false
			for _, ev := range evs {
				switch ev.Type {
				case "autofix.pushed":
					did = true
				case "agent.completed":
					if c, err := strconv.ParseFloat(ev.Attrs["cost_usd"], 64); err == nil && c >= 0 {
						usd += c
					}
				}
			}
			if did {
				fixed++
			}
		}
		st.AutoFix.Sample, st.Spend.Sample = read, read
		if read == 0 {
			st.AutoFix.Reason, st.Spend.Reason = "audit read failed", "audit read failed"
		} else {
			v := float64(fixed) / float64(read)
			st.AutoFix.Value = &v
			usd = math.Round(usd*100) / 100
			st.Spend.AgentUSD = &usd
		}
	}
	return st
}

// percentile is the nearest-rank percentile of an ascending, non-empty slice.
func percentile(sorted []float64, p float64) float64 {
	rank := int(math.Ceil(p * float64(len(sorted))))
	return sorted[max(rank, 1)-1]
}

func (s *Server) statsHandler(w http.ResponseWriter, r *http.Request) {
	window, err := parseWindow(r.URL.Query().Get("window"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, problem{Error: err.Error()})
		return
	}
	st, err := s.stats(r.Context(), window)
	if err != nil {
		s.logf("stats", err)
		writeJSON(w, http.StatusInternalServerError, problem{Error: "store unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, st)
}
