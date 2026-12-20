// Package fakes provides in-memory Ports for local runs and tests. Each fake
// stands in for a production adapter named in the build stack.
package fakes

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sync"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

func sha(parts ...any) string {
	h := sha1.Sum([]byte(fmt.Sprint(parts...)))
	return hex.EncodeToString(h[:])
}

// Agent fakes the Strands agent. CostUSD is charged per call.
type Agent struct {
	CostUSD float64
	// Fail scripts failures: call n (Run and AutoFix share the count) returns Fail[n] when it is
	// non-nil; calls past the end succeed. Build errors with playbook.WithAttemptCost.
	Fail  []error
	mu    sync.Mutex
	prs   int
	calls int
}

func (a *Agent) next() error {
	a.calls++
	if a.calls <= len(a.Fail) {
		return a.Fail[a.calls-1]
	}
	return nil
}

func (a *Agent) Run(_ context.Context, req playbook.AgentRequest) (playbook.AgentResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.next(); err != nil {
		return playbook.AgentResult{}, err
	}
	res := playbook.AgentResult{
		Branch:  "factory/" + req.WorkOrder.ID,
		HeadSHA: sha(req.WorkOrder.ID, 0),
		CostUSD: a.CostUSD,
		Summary: "fake change for " + string(req.WorkOrder.WorkClass),
	}
	if req.Shadow {
		res.Branch = "shadow/" + req.WorkOrder.ID
		return res, nil
	}
	a.prs++
	res.PRNumber = a.prs
	return res, nil
}

func (a *Agent) AutoFix(_ context.Context, req playbook.AutoFixRequest) (playbook.AgentResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.next(); err != nil {
		return playbook.AgentResult{}, err
	}
	r := req.Agent
	r.HeadSHA = sha(req.WorkOrder.ID, req.Attempt)
	r.CostUSD = a.CostUSD
	return r, nil
}

// CI fails the first FailFirst check runs, then passes.
type CI struct {
	FailFirst int
	mu        sync.Mutex
	calls     int
}

func (c *CI) ChecksForUpdate(ctx context.Context, req playbook.LandRequest, sha string) (playbook.ChecksResult, error) {
	return c.Checks(ctx, req.WorkOrder, sha)
}

func (c *CI) Checks(_ context.Context, _ workorder.WorkOrder, headSHA string) (playbook.ChecksResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.calls <= c.FailFirst {
		return playbook.ChecksResult{HeadSHA: headSHA, Failures: []string{"unit-tests"}}, nil
	}
	return playbook.ChecksResult{HeadSHA: headSHA, Passed: true}, nil
}

// Risk returns a fixed level.
type Risk struct{ Level workorder.RiskLevel }

func (r Risk) Score(context.Context, playbook.RiskRequest) (playbook.RiskResult, error) {
	lvl := r.Level
	if lvl == "" {
		lvl = workorder.RiskLow
	}
	return playbook.RiskResult{Level: lvl, Score: map[workorder.RiskLevel]float64{"low": 0.1, "medium": 0.5, "high": 0.9}[lvl]}, nil
}

// Lander pretends the merge queue landed the PR.
type Lander struct{}

func (Lander) Land(_ context.Context, req playbook.LandRequest) (playbook.LandResult, error) {
	return playbook.LandResult{LandedSHA: req.HeadSHA, MergeSHA: sha("merge", req.HeadSHA)}, nil
}

// Audit logs and keeps events in memory.
type Audit struct {
	Log    *slog.Logger
	mu     sync.Mutex
	Events []playbook.AuditEvent
}

// EventsFor returns the in-memory events of one Work Order, oldest first (Factory Console read path).
func (a *Audit) EventsFor(_ context.Context, workOrderID string) ([]playbook.AuditEvent, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []playbook.AuditEvent{}
	for _, ev := range a.Events {
		if ev.WorkOrderID == workOrderID {
			out = append(out, ev)
		}
	}
	return out, nil
}

func (a *Audit) Emit(ctx context.Context, ev playbook.AuditEvent) error {
	a.mu.Lock()
	a.Events = append(a.Events, ev)
	a.mu.Unlock()
	if a.Log != nil {
		a.Log.InfoContext(ctx, "audit", "work_order", ev.WorkOrderID, "type", ev.Type, "sha", ev.SHA, "attrs", ev.Attrs)
	}
	return nil
}
