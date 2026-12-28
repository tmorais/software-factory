package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

const reviewer = "agent://reviewer/pr-reviewer@software-factory"

// DecisionAuth holds only token digests. Empty configuration grants no access.
type DecisionAuth struct{ OwnerSHA256, ReviewerSHA256 string }

// bearer returns the single well-formed bearer token of r.
func bearer(r *http.Request) (string, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(r.Header.Values("Authorization")) != 1 || len(token) < 64 || strings.ContainsAny(token, " ,\t") {
		return "", false
	}
	return token, true
}

func digestOf(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return []byte(hex.EncodeToString(sum[:]))
}

// identity names the holder of token: "owner", the reviewer, or "" when unknown. Equal digests grant nothing.
func (a DecisionAuth) identity(token string) string {
	if a.OwnerSHA256 == a.ReviewerSHA256 {
		return ""
	}
	digest := digestOf(token)
	switch {
	case subtle.ConstantTimeCompare(digest, []byte(a.OwnerSHA256)) == 1:
		return "owner"
	case subtle.ConstantTimeCompare(digest, []byte(a.ReviewerSHA256)) == 1:
		return reviewer
	}
	return ""
}

func (a DecisionAuth) isOwner(token string) bool { return a.identity(token) == "owner" }

func (a DecisionAuth) isKnown(token string) bool { return a.identity(token) != "" }

// inScope reports whether identity may submit or decide wo: the reviewer's delegation stops at A2 code changes.
func inScope(identity string, wo workorder.WorkOrder) bool {
	if identity == reviewer {
		switch wo.AutonomyLevel {
		case workorder.A0, workorder.A1, workorder.A2:
			switch wo.WorkClass {
			case workorder.ClassFeature, workorder.ClassRefactor, workorder.ClassBugfix:
				return true
			}
		}
		return false
	}
	return identity == "owner"
}

// scoped returns the caller's identity when wo is within its scope, and refuses the request otherwise. It runs
// after requireToken, once the Work Order is known.
func (s *Server) scoped(w http.ResponseWriter, r *http.Request, wo workorder.WorkOrder) (string, bool) {
	token, _ := bearer(r)
	identity := s.Decisions.identity(token)
	if !inScope(identity, wo) {
		s.denyWorkOrder(w, r, http.StatusForbidden, "forbidden")
		return "", false
	}
	return identity, true
}

// requireToken runs next for a request whose bearer token allow accepts. Every other request goes to deny,
// before the body is read or anything is looked up.
func requireToken(allow func(token string) bool, deny func(http.ResponseWriter, *http.Request, int, string), next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearer(r)
		switch {
		case !ok:
			deny(w, r, http.StatusUnauthorized, "bearer token required")
		case !allow(token):
			deny(w, r, http.StatusForbidden, "forbidden")
		default:
			next(w, r)
		}
	}
}

// denyWorkOrder records a refused submission or decision, bounded like intake refusals (spec 320).
func (s *Server) denyWorkOrder(w http.ResponseWriter, r *http.Request, status int, reason string) {
	actor := "unknown"
	if token, ok := bearer(r); ok && s.Decisions.isKnown(token) {
		actor = s.Decisions.identity(token)
	}
	ev := playbook.AuditEvent{Type: "workorder.denied", Attrs: map[string]string{"reason": reason, "actor": actor}}
	window := &s.submitDenials
	if id := r.PathValue("id"); id != "" {
		ev.Type, window = "gate.human-denied", &s.decisionDenials
		if workorder.ValidID(id) { // caller-supplied text never reaches the audit log
			ev.WorkOrderID = id
		}
	}
	s.denyAudited(w, r, window, status, reason, ev)
}

func (s *Server) readDecision(w http.ResponseWriter, r *http.Request, rec workorder.Record, principal string) (playbook.HumanDecision, bool) {
	wo := rec.WorkOrder
	self := isSelfTarget(wo.Target.Repo)
	deny := func(status int, reason string) (playbook.HumanDecision, bool) {
		if self {
			ev := playbook.AuditEvent{WorkOrderID: wo.ID, Type: "gate.human-denied", At: time.Now().UTC(), Attrs: map[string]string{"reason": reason}}
			if s.DecisionAudit == nil || s.DecisionAudit.Emit(r.Context(), ev) != nil {
				status, reason = http.StatusServiceUnavailable, "decision audit unavailable"
			}
		}
		writeJSON(w, status, problem{Error: reason})
		return playbook.HumanDecision{}, false
	}
	var input struct {
		playbook.HumanDecision
		Approve *bool `json:"approve"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
		return deny(400, "malformed decision")
	}
	d := input.HumanDecision
	if d.By != principal {
		s.denyWorkOrder(w, r, http.StatusForbidden, "decision forbidden")
		return playbook.HumanDecision{}, false
	}
	if input.Approve == nil {
		return deny(400, "decision needs approve and by")
	}
	d.Approve = *input.Approve
	if self || d.HeadSHA != "" || d.ProofRef != "" {
		if !d.ValidBinding(self && d.Approve) {
			return deny(400, "invalid decision evidence")
		}
		st, err := s.Runner.State(r.Context(), wo.ID)
		if err != nil {
			return deny(503, "decision state unavailable")
		}
		if st.Status != workorder.StatusAwaitingHuman || st.HeadSHA != d.HeadSHA {
			return deny(409, "decision does not match waiting head")
		}
	}
	if rec.Status != workorder.StatusAwaitingHuman {
		return deny(http.StatusConflict, "work order is "+string(rec.Status)+", not awaiting-human")
	}
	return d.ForSignal(), true
}
