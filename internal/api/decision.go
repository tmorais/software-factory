package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

const reviewer = "agent://reviewer/pr-reviewer@software-factory"

// DecisionAuth holds only token digests. Empty configuration grants no access.
type DecisionAuth struct{ OwnerSHA256, ReviewerSHA256 string }

func (a DecisionAuth) principal(r *http.Request, wo workorder.WorkOrder) string {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(r.Header.Values("Authorization")) != 1 || len(token) < 64 || strings.ContainsAny(token, " ,\t") || a.OwnerSHA256 == a.ReviewerSHA256 {
		return ""
	}
	sum := sha256.Sum256([]byte(token))
	digest := []byte(hex.EncodeToString(sum[:]))
	if subtle.ConstantTimeCompare(digest, []byte(a.OwnerSHA256)) == 1 {
		return "owner"
	}
	if subtle.ConstantTimeCompare(digest, []byte(a.ReviewerSHA256)) == 1 {
		switch wo.AutonomyLevel {
		case workorder.A0, workorder.A1, workorder.A2:
			switch wo.WorkClass {
			case workorder.ClassFeature, workorder.ClassRefactor, workorder.ClassBugfix:
				return reviewer
			}
		}
	}
	return ""
}

var decisionHead = regexp.MustCompile("^[0-9a-f]{40}$")
var decisionProof = regexp.MustCompile("^[0-9a-f]{64}$")

func (s *Server) readDecision(w http.ResponseWriter, r *http.Request, rec workorder.Record) (playbook.HumanDecision, bool) {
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
	if self {
		principal := s.Decisions.principal(r, wo)
		if principal == "" || d.By != principal {
			return deny(403, "decision forbidden")
		}
		d.By = principal
	}
	if input.Approve == nil || strings.TrimSpace(d.By) == "" {
		return deny(400, "decision needs approve and by")
	}
	d.Approve = *input.Approve
	if self || d.HeadSHA != "" || d.ProofRef != "" {
		if !decisionHead.MatchString(d.HeadSHA) || ((self && d.Approve || d.ProofRef != "") && !decisionProof.MatchString(d.ProofRef)) {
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
