package playbook

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/workorder"
)

// Workflow runs one Work Order through the factory loops.
//
//	A0  agent on shadow branch → stop (shadow-completed)
//	A1+ agent opens PR → PR loop (Auto-Fix from A2) → risk → gate → land
//	gate: A3+ with low risk inside the ceiling lands via policy; everything else waits for a human
//
// The kill switch is checked before every step that changes the world, and the
// Work Order budget is enforced after every step that spends tokens.
func Workflow(ctx workflow.Context, in Input) (State, error) {
	wo := in.WorkOrder
	cfg := in.Config
	if cfg.MaxAutoFixAttempts == 0 && cfg.HumanGateTimeout == 0 {
		cfg = DefaultConfig()
	}
	r := &run{ctx: ctx, wo: wo, cfg: cfg, st: State{Status: workorder.StatusRunning}}
	r.chargeFailed = workflow.GetVersion(ctx, "failed-attempt-budget", workflow.DefaultVersion, 1) == 1
	if err := workflow.SetQueryHandler(ctx, QueryState, func() (State, error) { return r.st, nil }); err != nil {
		return r.st, err
	}
	return r.execute()
}

type run struct {
	ctx workflow.Context
	wo  workorder.WorkOrder
	cfg Config
	st  State
	// chargeFailed: failed agent attempts count toward the budget (spec 66). Runs started
	// before this version keep the old behaviour on replay.
	chargeFailed bool
	a            *Activities // nil receiver: used only for method references
}

func (r *run) short() workflow.Context {
	return workflow.WithActivityOptions(r.ctx, workflow.ActivityOptions{
		StartToCloseTimeout: time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 5},
	})
}

func (r *run) long() workflow.Context {
	return workflow.WithActivityOptions(r.ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 45 * time.Minute,
		HeartbeatTimeout:    2 * time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 2},
	})
}

// landCtx is long() with room for the per-repo wait: the Lander may queue behind other PRs,
// re-run CI after update-branch (up to 20 min) and poll required checks. Activity options are
// not part of the command history, so this is replay-safe.
func (r *run) landCtx() workflow.Context {
	return workflow.WithActivityOptions(r.ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 90 * time.Minute,
		HeartbeatTimeout:    2 * time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 2},
	})
}

func (r *run) audit(typ string, attrs map[string]string) {
	ev := AuditEvent{WorkOrderID: r.wo.ID, Type: typ, SHA: r.st.HeadSHA, At: workflow.Now(r.ctx), Attrs: attrs}
	// Audit is required evidence (P09): retry without limit, so the run blocks
	// rather than proceeding without a record.
	actx := workflow.WithActivityOptions(r.ctx, workflow.ActivityOptions{
		StartToCloseTimeout: time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 0, MaximumInterval: time.Minute},
	})
	_ = workflow.ExecuteActivity(actx, r.a.EmitAudit, ev).Get(r.ctx, nil)
}

func (r *run) setStatus(s workorder.Status, reason string) {
	r.st.Status = s
	r.st.Reason = reason
	info := workflow.GetInfo(r.ctx)
	_ = workflow.ExecuteActivity(r.short(), r.a.UpdateStatus,
		StatusUpdate{WorkOrderID: r.wo.ID, Status: s, RunID: info.WorkflowExecution.RunID}).Get(r.ctx, nil)
}

func (r *run) finish(s workorder.Status, reason string) (State, error) {
	report := r.st.PRNumber > 0 && (s == workorder.StatusFailed || s == workorder.StatusHalted || s == workorder.StatusRejected) &&
		workflow.GetVersion(r.ctx, "terminal-pr-reason", workflow.DefaultVersion, 1) == 1
	if report {
		reason = publicReason(reason)
	}
	r.setStatus(s, reason)
	r.audit("workorder."+string(s), map[string]string{"reason": reason})
	if report {
		msg := TerminalReport{Repo: r.wo.Target.Repo, PRNumber: r.st.PRNumber, RunID: workflow.GetInfo(r.ctx).WorkflowExecution.RunID, Status: s, Reason: reason}
		if err := workflow.ExecuteActivity(r.short(), r.a.ReportTerminal, msg).Get(r.ctx, nil); err != nil {
			workflow.GetLogger(r.ctx).Warn("terminal PR comment delivery failed", "pr", r.st.PRNumber)
		}
	}
	return r.st, nil
}

// killed reports whether the kill switch is on and records why.
func (r *run) killed(step string) bool {
	var res KillCheckResult
	if err := workflow.ExecuteActivity(r.short(), r.a.CheckKillSwitch, string(r.wo.WorkClass)).Get(r.ctx, &res); err != nil {
		res = KillCheckResult{Killed: true, Reason: "kill switch check failed: " + err.Error()}
	}
	if !res.Killed && workflow.GetVersion(r.ctx, "selfhost-kill-flag", workflow.DefaultVersion, 1) == 1 {
		// Global and class flags win (checked first); then the self-hosting flag for this repo (spec 71).
		if err := workflow.ExecuteActivity(r.short(), r.a.CheckSelfHostingKill, r.wo.Target.Repo).Get(r.ctx, &res); err != nil {
			res = KillCheckResult{Killed: true, Reason: "self-hosting kill check failed: " + err.Error()}
		}
	}
	if res.Killed {
		r.st.Reason = fmt.Sprintf("halted before %s: %s", step, res.Reason)
	}
	return res.Killed
}

// once is long() without activity-level retries: the workflow retries agent attempts itself so
// every attempt's spend is charged (spec 66). Activity options are not part of the command history.
func (r *run) once() workflow.Context {
	return workflow.WithActivityOptions(r.ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 45 * time.Minute,
		HeartbeatTimeout:    2 * time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 1},
	})
}

const (
	// maxAgentAttempts matches the former activity retry policy (2 attempts).
	maxAgentAttempts = 2
	// unknownAttemptFraction of max_usd is charged for unknown spend outside self-hosting and on replay.
	unknownAttemptFraction = 0.25
)

// haltedDuring audits a kill switch that stopped an activity part way and returns the reason,
// naming the step and the flag. Only the flag name leaves the activity error.
func (r *run) haltedDuring(step string, failure *temporal.ApplicationError) string {
	flag := "unknown"
	for _, key := range []string{killswitch.GlobalFlag, killswitch.SelfHostingFlag, killswitch.ClassFlag(string(r.wo.WorkClass))} {
		if strings.Contains(failure.Message(), key) {
			flag = key
			break
		}
	}
	r.audit(step+".halted", map[string]string{"step": step, "flag": flag})
	return "halted during " + step + ": " + flag
}

// agentStep runs one agent activity (agent or Auto-Fix). Every failed attempt is charged and
// audited under its attempt id; retryable failures run again up to maxAgentAttempts. A non-empty
// returned status is the terminal outcome to finish with.
func (r *run) agentStep(step, label string, act, req any) (AgentResult, workorder.Status, string) {
	for n := 1; ; n++ {
		switch v := req.(type) {
		case AgentRequest:
			v.SpentUSD = r.st.SpentUSD
			req = v
		case AutoFixRequest:
			v.SpentUSD = r.st.SpentUSD
			req = v
		}
		var out AgentResult
		err := workflow.ExecuteActivity(r.once(), act, req).Get(r.ctx, &out)
		if err == nil {
			return out, "", ""
		}
		c, nonRetryable := attemptCostOf(err)
		attrs := map[string]string{"attempt_id": fmt.Sprintf("%s#%d", step, n), "error": truncateAttr(err.Error())}
		// Preserve the retry decision already recorded by older histories.
		reserve := !c.Known && strings.EqualFold(r.wo.Target.Repo, killswitch.DefaultSelfRepo) &&
			workflow.GetVersion(r.ctx, "self-unknown-spend", workflow.DefaultVersion, 1) == 1
		if reserve {
			attrs["cost_lower_bound_usd"] = fmt.Sprint(c.CostUSD)
			c.CostUSD = max(c.CostUSD, r.wo.Policy.Budget.MaxUSD-r.st.SpentUSD)
			attrs["cost_reason"] = "incomplete spend: remaining allowance reserved"
		} else if !c.Known {
			c.CostUSD += unknownAttemptFraction * r.wo.Policy.Budget.MaxUSD
			attrs["cost_reason"] = fmt.Sprintf("agent did not report its spend: charged %.0f%% of max_usd", unknownAttemptFraction*100)
		}
		attrs["cost_usd"] = fmt.Sprintf("%.2f", c.CostUSD)
		attrs["cost_known"] = fmt.Sprint(c.Known)
		over := r.spend(c.CostUSD)
		r.audit("agent.attempt.failed", attrs)
		// The adapter refused to push or open the PR (spec 248). This wins over the budget reason.
		var failure *temporal.ApplicationError
		if errors.As(err, &failure) && failure.Type() == "KillSwitch" {
			return out, workorder.StatusHalted, r.haltedDuring(label, failure)
		}
		if reserve {
			return out, workorder.StatusHalted, "self-hosting spend requires reconciliation"
		}
		if over {
			return out, workorder.StatusHalted, r.overBudgetReason()
		}
		if nonRetryable || n >= maxAgentAttempts {
			return out, workorder.StatusFailed, label + " failed: " + err.Error()
		}
		if r.killed(step) { // a retry is a new world-changing run
			return out, workorder.StatusHalted, r.st.Reason
		}
	}
}

func truncateAttr(s string) string {
	if len(s) > 500 {
		return s[:500] + "…"
	}
	return s
}

func (r *run) spend(usd float64) bool {
	r.st.SpentUSD += usd
	return r.st.SpentUSD > r.wo.Policy.Budget.MaxUSD
}

func (r *run) overBudgetReason() string {
	return fmt.Sprintf("budget exceeded: spent $%.2f of $%.2f", r.st.SpentUSD, r.wo.Policy.Budget.MaxUSD)
}

func (r *run) execute() (State, error) {
	r.setStatus(workorder.StatusRunning, "")
	r.audit("workorder.started", map[string]string{
		"class": string(r.wo.WorkClass), "autonomy": string(r.wo.AutonomyLevel),
	})

	// 1. Agent makes the change.
	if r.killed("agent") {
		return r.finish(workorder.StatusHalted, r.st.Reason)
	}
	shadow := r.wo.AutonomyLevel == workorder.A0
	var ag AgentResult
	if r.chargeFailed {
		var status workorder.Status
		var reason string
		if ag, status, reason = r.agentStep("agent", "agent", r.a.RunAgent, AgentRequest{WorkOrder: r.wo, Shadow: shadow}); status != "" {
			return r.finish(status, reason)
		}
	} else if err := workflow.ExecuteActivity(r.long(), r.a.RunAgent, AgentRequest{WorkOrder: r.wo, Shadow: shadow}).Get(r.ctx, &ag); err != nil {
		return r.finish(workorder.StatusFailed, "agent failed: "+err.Error())
	}
	r.st.Branch, r.st.HeadSHA, r.st.PRNumber = ag.Branch, ag.HeadSHA, ag.PRNumber
	r.audit("agent.completed", map[string]string{"branch": ag.Branch, "cost_usd": fmt.Sprintf("%.2f", ag.CostUSD)})
	if r.spend(ag.CostUSD) {
		return r.finish(workorder.StatusHalted, r.overBudgetReason())
	}
	if shadow {
		return r.finish(workorder.StatusShadowCompleted, "A0 shadow run: no PR opened")
	}

	// Histories already in the PR loop retain terminal Land errors. New runs
	// reuse the same attempt counter and spend across every landing cycle.
	recoverRed := workflow.GetVersion(r.ctx, "lander-autofix", workflow.DefaultVersion, 1) == 1
	approvedHead := workflow.GetVersion(r.ctx, "approved-head-v1", workflow.DefaultVersion, 1) == 1
	strict := approvedHead && r.wo.AutonomyLevel == workorder.A2 && strings.EqualFold(r.wo.Target.Repo, killswitch.DefaultSelfRepo)
	var updated *ChecksResult
	requireDecisionHead := false
	for {
		// 2. PR loop: checks, Auto-Fix from A2 up.
		canFix := r.wo.AutonomyLevel.Rank() >= workorder.A2.Rank()
		for {
			var ch ChecksResult
			if updated != nil {
				ch = *updated
				updated = nil
			} else if err := workflow.ExecuteActivity(r.long(), r.a.RunChecks, r.wo, r.st.HeadSHA).Get(r.ctx, &ch); err != nil {
				return r.finish(workorder.StatusFailed, "checks failed to run: "+err.Error())
			}
			if (recoverRed && ch.HeadSHA != r.st.HeadSHA) || (strict && !decisionHead.MatchString(ch.HeadSHA)) {
				return r.finish(workorder.StatusFailed, "checks returned a different head")
			}
			if ch.Passed {
				r.audit("checks.passed", nil)
				break
			}
			r.audit("checks.failed", map[string]string{"failures": fmt.Sprint(ch.Failures)})
			if !canFix || r.st.AutoFixes >= r.cfg.MaxAutoFixAttempts {
				return r.finish(workorder.StatusFailed, fmt.Sprintf("checks red after %d auto-fix attempts", r.st.AutoFixes))
			}
			if r.killed("auto-fix") {
				return r.finish(workorder.StatusHalted, r.st.Reason)
			}
			r.st.AutoFixes++
			var fixed AgentResult
			if recoverRed {
				ag.HeadSHA = ch.HeadSHA
			}
			req := AutoFixRequest{WorkOrder: r.wo, Agent: ag, Checks: ch, Attempt: r.st.AutoFixes}
			if r.chargeFailed {
				var status workorder.Status
				var reason string
				if fixed, status, reason = r.agentStep(fmt.Sprintf("autofix-%d", r.st.AutoFixes), "auto-fix", r.a.AutoFix, req); status != "" {
					return r.finish(status, reason)
				}
			} else if err := workflow.ExecuteActivity(r.long(), r.a.AutoFix, req).Get(r.ctx, &fixed); err != nil {
				return r.finish(workorder.StatusFailed, "auto-fix failed: "+err.Error())
			}
			r.st.HeadSHA = fixed.HeadSHA
			pushed := map[string]string{"attempt": fmt.Sprint(r.st.AutoFixes)}
			if r.chargeFailed {
				pushed["cost_usd"] = fmt.Sprintf("%.2f", fixed.CostUSD)
			}
			r.audit("autofix.pushed", pushed)
			if r.spend(fixed.CostUSD) {
				return r.finish(workorder.StatusHalted, r.overBudgetReason())
			}
		}

		// 3. Risk on the exact SHA, then the policy gate.
		var risk RiskResult
		if err := workflow.ExecuteActivity(r.short(), r.a.ScoreRisk, RiskRequest{WorkOrder: r.wo, HeadSHA: r.st.HeadSHA}).Get(r.ctx, &risk); err != nil {
			return r.finish(workorder.StatusFailed, "risk scoring failed: "+err.Error())
		}
		r.st.Risk = risk.Level
		riskAttrs := map[string]string{"level": string(risk.Level), "score": fmt.Sprintf("%.2f", risk.Score)}
		if len(risk.Reasons) > 0 {
			riskAttrs["reasons"] = strings.Join(risk.Reasons, " | ") // why, in the evidence chain (P09)
		}
		r.audit("risk.scored", riskAttrs)

		green := false
		if workflow.GetVersion(r.ctx, "policy-gate-port", workflow.DefaultVersion, 1) == workflow.DefaultVersion {
			// Runs started before the gate became a port keep the inline rule.
			green = workorder.GreenLaneEligible(r.wo.AutonomyLevel, risk.Level, r.wo.Policy.RiskCeiling)
			if green {
				r.audit("gate.green-lane", nil)
			}
		} else {
			var gd GateDecision
			req := GateRequest{WorkOrder: r.wo, HeadSHA: r.st.HeadSHA, Risk: risk}
			if err := workflow.ExecuteActivity(r.short(), r.a.EvaluateGate, req).Get(r.ctx, &gd); err != nil {
				gd = GateDecision{Outcome: GateRequireHuman, Reason: "policy gate activity failed, human required: " + err.Error()}
			}
			gateAttrs := map[string]string{"outcome": string(gd.Outcome), "engine": gd.Engine}
			if len(gd.PolicyIDs) > 0 {
				gateAttrs["policy_ids"] = strings.Join(gd.PolicyIDs, ",")
			}
			if gd.PolicyVersion != "" {
				gateAttrs["policy_version"] = gd.PolicyVersion
			}
			if gd.Reason != "" {
				gateAttrs["reason"] = gd.Reason
			}
			r.audit("gate.decided", gateAttrs)
			switch gd.Outcome {
			case GateDeny:
				return r.finish(workorder.StatusRejected, fmt.Sprintf("denied by policy %s: %s", strings.Join(gd.PolicyIDs, ","), gd.Reason))
			case GateAllowLand:
				if strict {
					break
				}
				green = true
				r.audit("gate.green-lane", nil)
			}
		}
		if green {
			r.st.Approver = "policy"
		} else {
			d, ok := r.awaitHuman(requireDecisionHead, strict)
			if !ok {
				return r.finish(workorder.StatusRejected, fmt.Sprintf("no human decision within %s", r.cfg.HumanGateTimeout))
			}
			if !d.Approve {
				if d.Reason == redactedReason {
					return r.finish(workorder.StatusRejected, redactedReason)
				}
				return r.finish(workorder.StatusRejected, "rejected by "+d.By+": "+d.Reason)
			}
			r.st.Approver = d.By
			r.setStatus(workorder.StatusRunning, "")
		}

		// 4. Land through the merge queue at the pinned SHA.
		if r.killed("land") {
			return r.finish(workorder.StatusHalted, r.st.Reason)
		}
		var landed LandResult
		lr := LandRequest{WorkOrder: r.wo, PRNumber: r.st.PRNumber, HeadSHA: r.st.HeadSHA, Approver: r.st.Approver}
		if strict {
			lr.Decision = r.st.Decision
		}
		if err := workflow.ExecuteActivity(r.landCtx(), r.a.Land, lr).Get(r.ctx, &landed); err != nil {
			var failure *temporal.ApplicationError
			errors.As(err, &failure)
			if approvedHead && failure != nil && failure.Type() == "KillSwitch" {
				return r.finish(workorder.StatusHalted, r.haltedDuring("land", failure))
			}
			var red ChecksResult
			if recoverRed && failure != nil && failure.Type() == ChecksRedAfterUpdate &&
				failure.Details(&red) == nil && !red.Passed && red.HeadSHA != "" && red.HeadSHA != lr.HeadSHA &&
				(!strict || decisionHead.MatchString(red.HeadSHA)) {
				if strict {
					r.st.Decision = nil
				}
				r.st.HeadSHA, r.st.Approver, r.st.Risk = red.HeadSHA, "", ""
				requireDecisionHead = workflow.GetVersion(r.ctx, "lander-repair-decision-head", workflow.DefaultVersion, 1) == 1
				updated = &red
				continue
			}
			return r.finish(workorder.StatusFailed, "landing failed: "+err.Error())
		}
		if strict && (landed.LandedSHA != lr.HeadSHA || !decisionHead.MatchString(landed.MergeSHA) || landed.MergeSHA == lr.HeadSHA) {
			return r.finish(workorder.StatusFailed, "inconsistent landing result")
		}
		r.st.MergeSHA = landed.MergeSHA
		if workflow.GetVersion(r.ctx, "land-metrics", workflow.DefaultVersion, 1) != workflow.DefaultVersion {
			// Queue metrics for ADR-0004; the OTel instruments hook in here (step 11).
			r.audit("land.completed", map[string]string{
				"merge_sha": landed.MergeSHA, "landed_sha": landed.LandedSHA,
				"slot_wait_ms": fmt.Sprint(landed.SlotWaitMS), "land_ms": fmt.Sprint(landed.LandMS),
				"branch_updated": fmt.Sprint(landed.BranchUpdated), "rebases": fmt.Sprint(landed.Rebases),
			})
		}
		return r.finish(workorder.StatusLanded, "approved by "+r.st.Approver)
	}
}

func (r *run) awaitHuman(requireHead, strict bool) (HumanDecision, bool) {
	r.setStatus(workorder.StatusAwaitingHuman, "risk "+string(r.st.Risk)+" or autonomy "+string(r.wo.AutonomyLevel)+" needs a human")
	r.audit("gate.human-requested", nil)
	ch := workflow.GetSignalChannel(r.ctx, SignalHumanDecision)
	var d HumanDecision
	got := false
	sel := workflow.NewSelector(r.ctx)
	sel.AddReceive(ch, func(c workflow.ReceiveChannel, _ bool) { c.Receive(r.ctx, &d); got = true })
	sel.AddFuture(workflow.NewTimer(r.ctx, r.cfg.HumanGateTimeout), func(workflow.Future) {})
	// Keep one deadline across buffered and delayed stale decisions.
	for {
		sel.Select(r.ctx)
		matches := d.HeadSHA == r.st.HeadSHA
		valid := !requireHead || matches
		if strict {
			valid = matches && strings.TrimSpace(d.By) != "" && d.ValidBinding(d.Approve)
		}
		if !got || valid {
			break
		}
		got = false
		d = HumanDecision{}
	}
	if got {
		d.HeadSHA = r.st.HeadSHA
		d = d.ForSignal()
		r.st.Decision = &DecisionEvidence{By: d.By, Approve: d.Approve, HeadSHA: d.HeadSHA, ProofRef: d.ProofRef}
		attrs := map[string]string{"by": d.By, "approve": fmt.Sprint(d.Approve), "head_sha": d.HeadSHA}
		if d.ProofRef != "" {
			attrs["proof_ref"] = d.ProofRef
		}
		r.audit("gate.human-decided", attrs)
	}
	return d, got
}

// ChecksRedAfterUpdate carries a ChecksResult for the new head in error details.
const ChecksRedAfterUpdate = "ChecksRedAfterUpdate"
