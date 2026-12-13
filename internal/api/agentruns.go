package api

// GET /v1/runs/{id}/agent (ADR-0015, ADR-0019, spec docs/specs/42-agent-runs.md): the agent invocations of one Work
// Order, read from the GenAI spans in Jaeger and enriched with the cost of the audit `agent.completed` events.
//
// Redaction (ADR-0015 rule 3): the response is built from an allow-list of span fields. Tags and logs are never
// copied, so prompts, tool arguments and file contents cannot reach the client even if a span carried them.
// Jaeger or audit trouble degrades the response with a reason; it is never a 500.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tmorais/software-factory/internal/workorder"
)

// Bounds on the work one agent-runs call may do.
const (
	DefaultAgentRunsLimit = 20
	MaxAgentRunsLimit     = 50
	maxToolNames          = 200
	maxSummaryTools       = 5
	jaegerLookback        = 7 * 24 * time.Hour
	maxJaegerBody         = 8 << 20
	agentService          = "factory-agent"
	workOrderTag          = "factory.work_order_id"
)

// jaegerTimeout bounds the one Jaeger query per request (a variable so tests can shrink it).
var jaegerTimeout = 3 * time.Second

var (
	safeNameRE  = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)
	safeModelRE = regexp.MustCompile(`^[A-Za-z0-9_.:/@-]{1,100}$`)
	hexIDRE     = regexp.MustCompile(`^[0-9a-f]{1,64}$`)
)

// AgentInvocation is one agent run (one `invoke_agent` span) as the read model shows it.
type AgentInvocation struct {
	TraceID       string    `json:"trace_id"`
	SpanID        string    `json:"span_id"`
	Agent         string    `json:"agent,omitempty"`
	Model         string    `json:"model,omitempty"`
	StartedAt     time.Time `json:"started_at"`
	DurationMS    int64     `json:"duration_ms"`
	InputTokens   *int64    `json:"input_tokens"`
	OutputTokens  *int64    `json:"output_tokens"`
	ToolCalls     []string  `json:"tool_calls"`
	ToolCallCount int       `json:"tool_call_count"`
	Outcome       string    `json:"outcome"` // ok | error
	Summary       string    `json:"summary"`
	TraceURL      string    `json:"trace_url,omitempty"`
}

// AgentCost is the agent spend recorded in the audit trail. Strands spans carry no cost, so it is
// a Work Order total, not per invocation.
type AgentCost struct {
	AgentUSD *float64 `json:"agent_usd"`
	Source   string   `json:"source"`
	Reason   string   `json:"reason,omitempty"`
}

// AuditAgentRun is one `agent.completed` audit event.
type AuditAgentRun struct {
	At      time.Time `json:"at"`
	Branch  string    `json:"branch,omitempty"`
	CostUSD *float64  `json:"cost_usd"`
}

// AgentRuns is the response of GET /v1/runs/{id}/agent.
type AgentRuns struct {
	WorkOrderID string            `json:"work_order_id"`
	Status      string            `json:"status"` // ok | degraded
	Reason      string            `json:"reason,omitempty"`
	Invocations []AgentInvocation `json:"invocations"`
	Truncated   bool              `json:"truncated"`
	Cost        AgentCost         `json:"cost"`
	AuditRuns   []AuditAgentRun   `json:"audit_runs"`
	JaegerURL   string            `json:"jaeger_search_url,omitempty"`
}

// jaegerQueryURL returns the parsed internal query base, or nil when Jaeger is off or misconfigured.
func (s *Server) jaegerQueryURL() *url.URL {
	if s.JaegerQueryURL == "" {
		return nil
	}
	u, err := url.Parse(strings.TrimRight(s.JaegerQueryURL, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil
	}
	return u
}

// jaegerUI returns the browser-facing base used for links, only when the query path is configured too.
func (s *Server) jaegerUI() string {
	if s.jaegerQueryURL() == nil {
		return ""
	}
	u, err := url.Parse(strings.TrimRight(s.JaegerUIURL, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.String()
}

// jaegerSearchURL is the Jaeger UI search for the agent traces of one Work Order ("" when unavailable).
func (s *Server) jaegerSearchURL(id string) string {
	ui := s.jaegerUI()
	if ui == "" {
		return ""
	}
	tags, _ := json.Marshal(map[string]string{workOrderTag: id})
	q := url.Values{"service": {agentService}, "tags": {string(tags)}, "lookback": {"7d"}}
	return ui + "/search?" + q.Encode()
}

// agentRuns builds the read model for one (existing) Work Order.
func (s *Server) agentRuns(ctx context.Context, id string, limit int) AgentRuns {
	out := AgentRuns{WorkOrderID: id, Status: "ok", Invocations: []AgentInvocation{}, AuditRuns: []AuditAgentRun{}}
	out.Cost, out.AuditRuns = s.auditAgentCost(ctx, id)

	base := s.jaegerQueryURL()
	if base == nil {
		out.Status, out.Reason = "degraded", "jaeger not configured"
		return out
	}
	out.JaegerURL = s.jaegerSearchURL(id)
	traces, reason := s.fetchJaegerTraces(ctx, base, id, limit)
	if reason != "" {
		out.Status, out.Reason = "degraded", reason
		return out
	}
	out.Invocations, out.Truncated = buildInvocations(traces, limit, s.jaegerUI())
	if len(traces) >= limit {
		out.Truncated = true
	}
	return out
}

// auditAgentCost sums cost_usd over the agent.completed events and lists them.
func (s *Server) auditAgentCost(ctx context.Context, id string) (AgentCost, []AuditAgentRun) {
	cost := AgentCost{Source: "audit"}
	runs := []AuditAgentRun{}
	if s.Audit == nil {
		cost.Reason = "audit sink unavailable"
		return cost, runs
	}
	evs, err := s.Audit.EventsFor(ctx, id)
	if err != nil {
		s.logf("audit read", err)
		cost.Reason = "audit read failed"
		return cost, runs
	}
	total := 0.0
	for _, ev := range evs {
		if ev.Type != "agent.completed" {
			continue
		}
		r := AuditAgentRun{At: ev.At.UTC(), Branch: redact("branch", ev.Attrs["branch"])}
		if c, err := strconv.ParseFloat(ev.Attrs["cost_usd"], 64); err == nil && c >= 0 {
			r.CostUSD = &c
			total += c
		}
		runs = append(runs, r)
	}
	if len(runs) == 0 {
		cost.Reason = "no agent run recorded"
		return cost, runs
	}
	cost.AgentUSD = &total
	return cost, runs
}

// Jaeger query API (the JSON the Jaeger UI itself uses): only the fields read below are decoded.
type jaegerResponse struct {
	Data []jaegerTrace `json:"data"`
}

type jaegerTrace struct {
	TraceID string       `json:"traceID"`
	Spans   []jaegerSpan `json:"spans"`
}

type jaegerSpan struct {
	SpanID        string `json:"spanID"`
	OperationName string `json:"operationName"`
	References    []struct {
		RefType string `json:"refType"`
		SpanID  string `json:"spanID"`
	} `json:"references"`
	StartTime int64 `json:"startTime"` // microseconds since epoch
	Duration  int64 `json:"duration"`  // microseconds
	Tags      []struct {
		Key   string `json:"key"`
		Value any    `json:"value"`
	} `json:"tags"`
}

// fetchJaegerTraces runs the single, bounded trace query. The returned reason is "" on success.
func (s *Server) fetchJaegerTraces(ctx context.Context, base *url.URL, id string, limit int) ([]jaegerTrace, string) {
	now := s.clock()
	tags, _ := json.Marshal(map[string]string{workOrderTag: id})
	q := url.Values{
		"service": {agentService},
		"tags":    {string(tags)},
		"limit":   {strconv.Itoa(limit)},
		"start":   {strconv.FormatInt(now.Add(-jaegerLookback).UnixMicro(), 10)},
		"end":     {strconv.FormatInt(now.UnixMicro(), 10)},
	}
	u := *base
	u.Path = strings.TrimRight(u.Path, "/") + "/api/traces"
	u.RawQuery = q.Encode()

	ctx, cancel := context.WithTimeout(ctx, jaegerTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "jaeger not configured"
	}
	req.Header.Set("Accept", "application/json")
	client := &http.Client{
		Timeout:       jaegerTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		s.logf("jaeger query", err)
		var ne net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
			return nil, "jaeger timeout"
		}
		return nil, "jaeger unreachable"
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		s.logf("jaeger query", fmt.Errorf("HTTP %d", resp.StatusCode))
		return nil, "jaeger error"
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJaegerBody+1))
	if err != nil {
		s.logf("jaeger read", err)
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, "jaeger timeout"
		}
		return nil, "jaeger unreachable"
	}
	if len(body) > maxJaegerBody {
		return nil, "jaeger response invalid"
	}
	var jr jaegerResponse
	if err := json.Unmarshal(body, &jr); err != nil {
		s.logf("jaeger decode", err)
		return nil, "jaeger response invalid"
	}
	return jr.Data, ""
}

// tagString and tagInt read one allow-listed tag; other tags are never looked at.
func (sp jaegerSpan) tagString(keys ...string) string {
	for _, k := range keys {
		for _, t := range sp.Tags {
			if t.Key == k {
				if v, ok := t.Value.(string); ok {
					return v
				}
			}
		}
	}
	return ""
}

func (sp jaegerSpan) tagInt(keys ...string) *int64 {
	for _, k := range keys {
		for _, t := range sp.Tags {
			if t.Key != k {
				continue
			}
			switch v := t.Value.(type) {
			case float64:
				n := int64(v)
				return &n
			case string:
				if n, err := strconv.ParseInt(v, 10, 64); err == nil {
					return &n
				}
			}
		}
	}
	return nil
}

func (sp jaegerSpan) operation() string {
	if op := sp.tagString("gen_ai.operation.name"); op != "" {
		return op
	}
	op, _, _ := strings.Cut(sp.OperationName, " ")
	return op
}

func (sp jaegerSpan) failed() bool {
	for _, t := range sp.Tags {
		if (t.Key == "error" && t.Value == true) || (t.Key == "otel.status_code" && t.Value == "ERROR") {
			return true
		}
	}
	return false
}

func (sp jaegerSpan) parent() string {
	for _, r := range sp.References {
		if r.RefType == "CHILD_OF" {
			return r.SpanID
		}
	}
	return ""
}

// safe returns v when it is a plain identifier; anything else is replaced, so content cannot ride in a name.
func safe(re *regexp.Regexp, key, v string) string {
	if v == "" {
		return ""
	}
	if !re.MatchString(v) || sensitiveRE.MatchString(key+"="+v) {
		return "[redacted]"
	}
	return v
}

// buildInvocations turns traces into invocations (newest `limit`, oldest first).
func buildInvocations(traces []jaegerTrace, limit int, uiBase string) ([]AgentInvocation, bool) {
	all := []AgentInvocation{}
	for _, tr := range traces {
		byID := make(map[string]jaegerSpan, len(tr.Spans))
		for _, sp := range tr.Spans {
			byID[sp.SpanID] = sp
		}
		// Attach each chat / execute_tool span to its nearest invoke_agent ancestor.
		type acc struct{ tools, chats []jaegerSpan }
		accs := map[string]*acc{}
		for _, sp := range tr.Spans {
			op := sp.operation()
			if op != "execute_tool" && op != "chat" {
				continue
			}
			p := sp.parent()
			for depth := 0; p != "" && depth < 32; depth++ {
				anc, ok := byID[p]
				if !ok {
					break
				}
				if anc.operation() == "invoke_agent" {
					a := accs[anc.SpanID]
					if a == nil {
						a = &acc{}
						accs[anc.SpanID] = a
					}
					if op == "execute_tool" {
						a.tools = append(a.tools, sp)
					} else {
						a.chats = append(a.chats, sp)
					}
					break
				}
				p = anc.parent()
			}
		}
		for _, sp := range tr.Spans {
			if sp.operation() != "invoke_agent" {
				continue
			}
			a := accs[sp.SpanID]
			if a == nil {
				a = &acc{}
			}
			inv := AgentInvocation{
				TraceID: tr.TraceID, SpanID: sp.SpanID,
				Agent:      safe(safeNameRE, "agent", sp.tagString("gen_ai.agent.name")),
				Model:      safe(safeModelRE, "model", sp.tagString("gen_ai.request.model", "gen_ai.response.model")),
				StartedAt:  time.UnixMicro(sp.StartTime).UTC(),
				DurationMS: sp.Duration / 1000,
				Outcome:    "ok", ToolCalls: []string{},
			}
			if sp.failed() {
				inv.Outcome = "error"
			}
			inv.InputTokens = sp.tagInt("gen_ai.usage.input_tokens", "gen_ai.usage.prompt_tokens")
			inv.OutputTokens = sp.tagInt("gen_ai.usage.output_tokens", "gen_ai.usage.completion_tokens")
			sort.SliceStable(a.chats, func(i, j int) bool { return a.chats[i].StartTime < a.chats[j].StartTime })
			for _, c := range a.chats {
				if inv.Model == "" {
					inv.Model = safe(safeModelRE, "model", c.tagString("gen_ai.request.model", "gen_ai.response.model"))
				}
			}
			if inv.InputTokens == nil {
				inv.InputTokens = sumTokens(a.chats, "gen_ai.usage.input_tokens", "gen_ai.usage.prompt_tokens")
			}
			if inv.OutputTokens == nil {
				inv.OutputTokens = sumTokens(a.chats, "gen_ai.usage.output_tokens", "gen_ai.usage.completion_tokens")
			}
			sort.SliceStable(a.tools, func(i, j int) bool { return a.tools[i].StartTime < a.tools[j].StartTime })
			inv.ToolCallCount = len(a.tools)
			for _, t := range a.tools {
				if len(inv.ToolCalls) >= maxToolNames {
					break
				}
				inv.ToolCalls = append(inv.ToolCalls, safe(safeNameRE, "tool", t.tagString("gen_ai.tool.name")))
			}
			inv.Summary = summarize(inv)
			if ui := uiBase; ui != "" && hexIDRE.MatchString(tr.TraceID) {
				inv.TraceURL = ui + "/trace/" + tr.TraceID
			}
			all = append(all, inv)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].StartedAt.Before(all[j].StartedAt) })
	truncated := false
	if len(all) > limit {
		all, truncated = all[len(all)-limit:], true
	}
	return all, truncated
}

func sumTokens(spans []jaegerSpan, keys ...string) *int64 {
	var total int64
	found := false
	for _, sp := range spans {
		if n := sp.tagInt(keys...); n != nil {
			total += *n
			found = true
		}
	}
	if !found {
		return nil
	}
	return &total
}

// summarize writes the redacted one-line summary from allow-listed fields only.
func summarize(inv AgentInvocation) string {
	name := inv.Agent
	if name == "" {
		name = "agent"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %d tool call", name, inv.ToolCallCount)
	if inv.ToolCallCount != 1 {
		b.WriteString("s")
	}
	if n := len(inv.ToolCalls); n > 0 {
		names := inv.ToolCalls
		more := ""
		if n > maxSummaryTools {
			names, more = names[:maxSummaryTools], ", ..."
		}
		fmt.Fprintf(&b, " (%s%s)", strings.Join(names, ", "), more)
	}
	if inv.InputTokens != nil || inv.OutputTokens != nil {
		in, out := int64(0), int64(0)
		if inv.InputTokens != nil {
			in = *inv.InputTokens
		}
		if inv.OutputTokens != nil {
			out = *inv.OutputTokens
		}
		fmt.Fprintf(&b, "; %d tokens in, %d out", in, out)
	}
	b.WriteString("; " + inv.Outcome)
	return b.String()
}

func (s *Server) agentRunsHandler(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	limit := DefaultAgentRunsLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxAgentRunsLimit {
			writeJSON(w, http.StatusBadRequest, problem{Error: "limit must be 1.." + strconv.Itoa(MaxAgentRunsLimit)})
			return
		}
		limit = n
	}
	if _, err := s.Store.Get(r.Context(), id); errors.Is(err, workorder.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, problem{Error: err.Error()})
		return
	} else if err != nil {
		s.logf("agent runs store", err)
		writeJSON(w, http.StatusInternalServerError, problem{Error: "store unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, s.agentRuns(r.Context(), id, limit))
}
