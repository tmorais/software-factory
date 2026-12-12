// Package cedar is the in-process policy gate (ADR-0018): it evaluates the Cedar policy files in
// /policies with the Cedar Go library. The `aws` profile loads the same files into Amazon Verified
// Permissions; this package is only the `local` evaluator.
//
// charter.go stays the source of ceilings: the class ceiling reaches the policy as an entity
// attribute (max_autonomy_rank), never as a number in a .cedar file.
package cedar

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	cedar "github.com/cedar-policy/cedar-go"
	"github.com/cedar-policy/cedar-go/types"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

// Engine names this evaluator in audit events.
const Engine = "cedar-go"

var (
	approverUID = types.NewEntityUID("Factory::Approver", "green-lane")
	actionUID   = types.NewEntityUID("Factory::Action", "approve_land")
)

// Gate implements playbook.PolicyGate over a loaded policy set.
type Gate struct {
	policies *cedar.PolicySet
	version  string
}

// New loads every *.cedar file in fsys (syntax-checked). Policy IDs come from the @id annotation,
// so audit events name stable policies rather than positions.
func New(fsys fs.FS) (*Gate, error) {
	files, err := fs.Glob(fsys, "*.cedar")
	if err != nil {
		return nil, fmt.Errorf("list policy files: %w", err)
	}
	if len(files) == 0 {
		return nil, errors.New("no *.cedar policy files found")
	}
	sort.Strings(files)
	ps := cedar.NewPolicySet()
	h := sha256.New()
	for _, f := range files {
		b, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, fmt.Errorf("read policy %s: %w", f, err)
		}
		h.Write([]byte(f))
		h.Write(b)
		parsed, err := cedar.NewPolicySetFromBytes(f, b)
		if err != nil {
			return nil, fmt.Errorf("parse policy %s: %w", f, err)
		}
		for id, p := range parsed.All() {
			name := string(id)
			if a, ok := p.Annotations()["id"]; ok {
				name = string(a)
			} else {
				name = path.Base(f) + "#" + name
			}
			if !ps.Add(cedar.PolicyID(name), p) {
				return nil, fmt.Errorf("duplicate policy id %q in %s", name, f)
			}
		}
	}
	return &Gate{policies: ps, version: hex.EncodeToString(h.Sum(nil))[:12]}, nil
}

// Evaluate decides allow-land / require-human / deny. Any evaluation error (a policy that could not
// be evaluated, a malformed entity) never allows: the result is require-human with the cause.
func (g *Gate) Evaluate(_ context.Context, req playbook.GateRequest) (playbook.GateDecision, error) {
	d := playbook.GateDecision{Engine: Engine, PolicyVersion: g.version, Outcome: playbook.GateRequireHuman}
	wo := req.WorkOrder

	hits := make([]types.Value, 0, len(req.Risk.Facts.ForbiddenHits))
	for _, h := range req.Risk.Facts.ForbiddenHits {
		hits = append(hits, types.String(h))
	}
	maxRank := -1
	if m, ok := workorder.MaxAutonomy[wo.WorkClass]; ok {
		maxRank = m.Rank()
	}
	resource := types.NewEntityUID("Factory::Change", types.String(wo.ID+"@"+req.HeadSHA))
	entities := types.EntityMap{
		approverUID: {UID: approverUID},
		resource: {UID: resource, Attributes: types.NewRecord(types.RecordMap{
			"work_class":           types.String(wo.WorkClass),
			"autonomy_rank":        types.Long(wo.AutonomyLevel.Rank()),
			"max_autonomy_rank":    types.Long(maxRank),
			"risk_rank":            types.Long(req.Risk.Level.Rank()),
			"risk_ceiling_rank":    types.Long(wo.Policy.RiskCeiling.Rank()),
			"forbidden_hit_count":  types.Long(len(hits)),
			"forbidden_hits":       types.NewSet(hits...),
			"tests_weakened_count": types.Long(req.Risk.Facts.TestsWeakened),
			"verification_changed": types.Boolean(req.Risk.Facts.VerificationChanged),
		})},
	}

	decision, diag := cedar.Authorize(g.policies, entities, cedar.Request{
		Principal: approverUID, Action: actionUID, Resource: resource,
	})
	for _, r := range diag.Reasons {
		d.PolicyIDs = append(d.PolicyIDs, string(r.PolicyID))
	}
	sort.Strings(d.PolicyIDs)

	if len(diag.Errors) > 0 {
		msgs := make([]string, 0, len(diag.Errors))
		for _, e := range diag.Errors {
			msgs = append(msgs, fmt.Sprintf("%s: %s", e.PolicyID, e.Message))
		}
		d.Outcome = playbook.GateRequireHuman
		d.PolicyIDs = nil
		d.Reason = "policy evaluation error, human required: " + strings.Join(msgs, "; ")
		return d, nil
	}
	switch {
	case decision == cedar.Allow:
		d.Outcome = playbook.GateAllowLand
		d.Reason = "green lane"
	case len(d.PolicyIDs) > 0: // a forbid fired
		d.Outcome = playbook.GateDeny
		d.Reason = "forbidden: " + strings.Join(d.PolicyIDs, ", ")
		if len(hits) > 0 {
			d.Reason += fmt.Sprintf(" (paths: %s)", strings.Join(req.Risk.Facts.ForbiddenHits, ", "))
		}
	default:
		d.Reason = "no policy permits landing without a human"
	}
	return d, nil
}
