package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/tmorais/software-factory/internal/intake"
	"github.com/tmorais/software-factory/internal/playbook"
)

// Inbox is the feedback intake the API serves (spec 278). *intake.Service implements it.
type Inbox interface {
	Record(ctx context.Context, sig intake.Signal) (id string, created bool, err error)
	Get(ctx context.Context, id string) (intake.Candidate, []intake.Evidence, error)
	List(ctx context.Context, state intake.State, limit int, cursor string) ([]intake.Candidate, string, error)
	Decide(ctx context.Context, id string, d intake.Decision) (intake.Candidate, error)
}

// maxIntakeRequest leaves room for 100 KB of text with every byte JSON-escaped.
const maxIntakeRequest = 1 << 20

func (s *Server) intakeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/signals", s.ownerOnly(s.recordSignal))
	mux.HandleFunc("GET /v1/candidates", s.ownerOnly(s.listCandidates))
	mux.HandleFunc("GET /v1/candidates/{id}", s.ownerOnly(s.getCandidate))
	mux.HandleFunc("POST /v1/candidates/{id}/decision", s.ownerOnly(s.decideCandidate))
}

// ownerOnly admits the owner token alone; the reviewer's delegation does not reach the inbox
// (ADR-0028). It runs before the body is read or a candidate is looked up.
func (s *Server) ownerOnly(next http.HandlerFunc) http.HandlerFunc {
	gated := requireToken(s.Decisions.isOwner, func(w http.ResponseWriter, r *http.Request, status int, reason string) {
		if r.Method == http.MethodPost && r.PathValue("id") != "" {
			s.denyIntake(w, r, status, reason)
			return
		}
		writeJSON(w, status, problem{Error: reason})
	}, next)
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		gated(w, r)
	}
}

// denialWindow is how often a caller with no recognised token can add to the audit chain, per status.
const denialWindow = time.Minute

const denialWriteTimeout = 5 * time.Second

// denials bounds those events: the first of a window is recorded, the rest are counted and the count goes
// into the next one recorded. The zero value is ready.
type denials struct {
	mu sync.Mutex
	by map[int]denialCount
}

type denialCount struct {
	at         time.Time
	suppressed int
}

func (d *denials) record(status int, now time.Time, emit func(suppressed int) error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	w := d.by[status]
	if !w.at.IsZero() && now.Sub(w.at) < denialWindow {
		w.suppressed++
		d.by[status] = w
		return nil
	}
	if err := emit(w.suppressed); err != nil {
		return err // no record, so the next request tries again
	}
	if d.by == nil {
		d.by = map[int]denialCount{}
	}
	d.by[status] = denialCount{at: now}
	return nil
}

// denyIntake records a refused decision before answering; without the record it answers 503.
func (s *Server) denyIntake(w http.ResponseWriter, r *http.Request, status int, reason string) {
	id := r.PathValue("id")
	if !intake.ValidID(id) {
		id = "invalid" // caller-supplied text never reaches the audit log
	}
	actor := "unknown"
	if token, ok := bearer(r); ok && s.Decisions.isOwner(token) {
		actor = "owner"
	}
	s.denyAudited(w, r, &s.denied, status, reason, playbook.AuditEvent{Type: "intake.denied", Attrs: map[string]string{
		"candidate": id, "actor": actor, "action": "decide"}})
}

// denyAudited records a refusal before answering; without the record it answers 503. A recognised token holder's
// refusals are always recorded, those of unknown callers are bounded by window. ev names the holder in "actor".
func (s *Server) denyAudited(w http.ResponseWriter, r *http.Request, window *denials, status int, reason string, ev playbook.AuditEvent) {
	now := time.Now().UTC()
	emit := func(suppressed int) error {
		if s.DecisionAudit == nil {
			return errors.New("no audit sink")
		}
		ev.At, ev.Attrs["status"] = now, strconv.Itoa(status)
		delete(ev.Attrs, "suppressed") // a retried emit must not keep an earlier count
		if suppressed > 0 {
			ev.Attrs["suppressed"] = strconv.Itoa(suppressed)
		}
		// The record does not depend on the refused client staying connected.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), denialWriteTimeout)
		defer cancel()
		return s.DecisionAudit.Emit(ctx, ev)
	}
	var err error
	if ev.Attrs["actor"] != "unknown" {
		err = emit(0)
	} else {
		err = window.record(status, now, emit)
	}
	if err != nil {
		status, reason = http.StatusServiceUnavailable, "decision audit unavailable"
	}
	writeJSON(w, status, problem{Error: reason})
}

// intakeProblem maps an intake error to a status. Messages never repeat submitted text.
func intakeProblem(err error) (int, string) {
	var invalid intake.InvalidError
	var rejected intake.RejectedError
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &invalid):
		return http.StatusBadRequest, invalid.Error()
	case errors.As(err, &tooLarge), errors.Is(err, intake.ErrTooLarge):
		return http.StatusRequestEntityTooLarge, intake.ErrTooLarge.Error()
	case errors.As(err, &rejected):
		return http.StatusUnprocessableEntity, rejected.Error()
	case errors.Is(err, intake.ErrNotFound):
		return http.StatusNotFound, intake.ErrNotFound.Error()
	case errors.Is(err, intake.ErrStale), errors.Is(err, intake.ErrState), errors.Is(err, intake.ErrPrivate):
		return http.StatusConflict, err.Error()
	case errors.Is(err, intake.ErrCap):
		return http.StatusTooManyRequests, intake.ErrCap.Error()
	}
	return http.StatusServiceUnavailable, "intake store unavailable"
}

func (s *Server) intakeError(w http.ResponseWriter, r *http.Request, err error) {
	status, msg := intakeProblem(err)
	if status == http.StatusServiceUnavailable {
		s.logf("intake", err)
	}
	if r.Method == http.MethodPost && r.PathValue("id") != "" {
		s.denyIntake(w, r, status, msg)
		return
	}
	writeJSON(w, status, problem{Error: msg})
}

func decodeIntake(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxIntakeRequest))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil && dec.Decode(new(any)) == io.EOF {
		return nil
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return err
	}
	return intake.InvalidError("malformed JSON request") // decoder errors quote the input
}

func (s *Server) recordSignal(w http.ResponseWriter, r *http.Request) {
	var sig intake.Signal
	if err := decodeIntake(w, r, &sig); err != nil {
		s.intakeError(w, r, err)
		return
	}
	id, created, err := s.Intake.Record(r.Context(), sig)
	if err != nil {
		s.intakeError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]string{"candidate_id": id})
}

func (s *Server) listCandidates(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 0
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			s.intakeError(w, r, intake.InvalidError("limit must be 1.."+strconv.Itoa(intake.MaxLimit)))
			return
		}
		limit = n
	}
	list, next, err := s.Intake.List(r.Context(), intake.State(q.Get("state")), limit, q.Get("cursor"))
	if err != nil {
		s.intakeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Candidates []intake.Candidate `json:"candidates"`
		NextCursor string             `json:"next_cursor,omitempty"`
	}{list, next})
}

func (s *Server) getCandidate(w http.ResponseWriter, r *http.Request) {
	c, evidence, err := s.Intake.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		s.intakeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Candidate intake.Candidate  `json:"candidate"`
		Evidence  []intake.Evidence `json:"evidence"`
	}{c, evidence})
}

func (s *Server) decideCandidate(w http.ResponseWriter, r *http.Request) {
	var d intake.Decision
	if err := decodeIntake(w, r, &d); err != nil {
		s.intakeError(w, r, err)
		return
	}
	c, err := s.Intake.Decide(r.Context(), r.PathValue("id"), d)
	if err != nil {
		s.intakeError(w, r, err)
		return
	}
	status := http.StatusOK
	if d.Action == intake.ActionApprove {
		status = http.StatusAccepted // published afterwards
	}
	writeJSON(w, status, c)
}
