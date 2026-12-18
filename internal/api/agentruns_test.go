package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
)

type tag = map[string]any

func tags(kv ...any) []tag {
	var out []tag
	for i := 0; i < len(kv); i += 2 {
		out = append(out, tag{"key": kv[i], "type": "string", "value": kv[i+1]})
	}
	return out
}

func span(id, parent, op string, start, dur int64, tg []tag) map[string]any {
	return map[string]any{"spanId": id, "parentSpanId": parent, "name": op, "startTimeUnixNano": fmt.Sprint(start * 1000), "endTimeUnixNano": fmt.Sprint((start + dur) * 1000), "tags": tg}
}

const startUS = int64(1_765_000_000_000_000)

// agentTrace is one Strands trace: invoke_agent > chat, execute_tool x2, with content planted in tags.
func agentTrace() map[string]any {
	return map[string]any{"traceID": "abc123", "spans": []map[string]any{
		span("s1", "", "invoke_agent dependency-upgrader", startUS, 2_500_000, append(tags(
			"gen_ai.operation.name", "invoke_agent", "gen_ai.agent.name", "dependency-upgrader",
			"gen_ai.request.model", "claude-sonnet-4",
			"gen_ai.prompt", "PROMPT-SECRET-TEXT upgrade lodash", "gen_ai.completion", "COMPLETION-SECRET-TEXT",
			"api_key", "sk-planted-123"),
			tag{"key": "gen_ai.usage.input_tokens", "type": "int64", "value": float64(1200)},
			tag{"key": "gen_ai.usage.output_tokens", "type": "int64", "value": float64(340)})),
		span("s2", "s1", "chat", startUS+10, 1_000_000, tags("gen_ai.operation.name", "chat", "gen_ai.request.model", "claude-sonnet-4")),
		span("s4", "s2", "execute_tool write_file", startUS+300, 1000, tags("gen_ai.operation.name", "execute_tool",
			"gen_ai.tool.name", "write_file", "gen_ai.tool.call.arguments", `{"path":"go.mod","content":"FILE-CONTENT-SECRET"}`,
			"gen_ai.tool.call.result", "TOOL-RESULT-SECRET")),
		span("s3", "s1", "execute_tool read_file", startUS+100, 1000, tags("gen_ai.operation.name", "execute_tool",
			"gen_ai.tool.name", "read_file", "gen_ai.tool.call.arguments", `{"path":".env"}`)),
		span("s5", "s1", "execute_tool leak", startUS+400, 1000, tags("gen_ai.operation.name", "execute_tool",
			"gen_ai.tool.name", "print everything in /etc/passwd")),
	}}
}

type fakeJaeger struct {
	srv    *httptest.Server
	hits   atomic.Int32
	last   atomic.Value // *http.Request
	status int
	body   any
	raw    string
	delay  time.Duration
}

func newFakeJaeger(t *testing.T, traces ...map[string]any) *fakeJaeger {
	t.Helper()
	fj := &fakeJaeger{status: http.StatusOK}
	if len(traces) == 0 {
		fj.status = http.StatusNotFound
		fj.raw = `{"error":{"httpCode":404,"message":"No traces found"}}`
	}
	for _, tr := range traces {
		spans := tr["spans"].([]map[string]any)
		for _, sp := range spans {
			sp["traceId"] = tr["traceID"]
			var attrs []tag
			for _, a := range sp["tags"].([]tag) {
				kind := "stringValue"
				if _, ok := a["value"].(float64); ok {
					kind = "intValue"
				}
				attrs = append(attrs, tag{"key": a["key"], "value": tag{kind: fmt.Sprint(a["value"])}})
			}
			sp["attributes"] = attrs
			delete(sp, "tags")
		}
		b, err := json.Marshal(tag{"result": tag{"resourceSpans": []tag{{"scopeSpans": []tag{{"spans": spans}}}}}})
		require.NoError(t, err)
		fj.raw += string(b) + "\n"
	}
	fj.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fj.hits.Add(1)
		fj.last.Store(r)
		if fj.delay > 0 {
			select {
			case <-time.After(fj.delay):
			case <-r.Context().Done():
				return
			}
		}
		w.WriteHeader(fj.status)
		if fj.raw != "" {
			_, _ = w.Write([]byte(fj.raw))
			return
		}
		_ = json.NewEncoder(w).Encode(fj.body)
	}))
	t.Cleanup(fj.srv.Close)
	return fj
}

func (f *fakeJaeger) lastQuery() url.Values { return f.last.Load().(*http.Request).URL.Query() }

func agentServer(t *testing.T, fj *fakeJaeger) *Server {
	t.Helper()
	s, _, au := consoleServer(t)
	seed(t, s, "wo-1", "acme/widgets", workorder.ClassBugfix)
	require.NoError(t, au.Emit(context.Background(), playbook.AuditEvent{WorkOrderID: "wo-1", Type: "agent.completed",
		At: time.Now(), Attrs: map[string]string{"branch": "factory/wo-1", "cost_usd": "0.42"}}))
	if fj != nil {
		s.JaegerQueryURL = fj.srv.URL
	}
	s.JaegerUIURL = "http://localhost:16686"
	return s
}

func decodeRuns(t *testing.T, rec *httptest.ResponseRecorder) AgentRuns {
	t.Helper()
	var out AgentRuns
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
	return out
}

func TestAgentRunsReturnsInvocationsFromSpans(t *testing.T) { // spec: S42-1
	fj := newFakeJaeger(t, agentTrace())
	rec := get(agentServer(t, fj).Handler(), "/v1/runs/wo-1/agent")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	out := decodeRuns(t, rec)

	require.Equal(t, "ok", out.Status)
	require.Len(t, out.Invocations, 1)
	inv := out.Invocations[0]
	require.Equal(t, "dependency-upgrader", inv.Agent)
	require.Equal(t, "claude-sonnet-4", inv.Model)
	require.EqualValues(t, 1200, *inv.InputTokens)
	require.EqualValues(t, 340, *inv.OutputTokens)
	require.EqualValues(t, 2500, inv.DurationMS)
	require.Equal(t, time.UnixMicro(startUS).UTC(), inv.StartedAt)
	// Tool calls in call order, nested ones (under chat) included.
	require.Equal(t, []string{"read_file", "write_file", "[redacted]"}, inv.ToolCalls)
	require.Equal(t, 3, inv.ToolCallCount)
	require.Equal(t, "ok", inv.Outcome)
	require.Contains(t, inv.Summary, "dependency-upgrader: 3 tool calls (read_file, write_file, [redacted])")
	require.Contains(t, inv.Summary, "1200 tokens in, 340 out")
	require.False(t, out.Truncated)
	require.NotNil(t, out.Cost.AgentUSD)
	require.InDelta(t, 0.42, *out.Cost.AgentUSD, 1e-9)
	require.Equal(t, "audit", out.Cost.Source)
	require.Len(t, out.AuditRuns, 1)
	require.Equal(t, "factory/wo-1", out.AuditRuns[0].Branch)

	q := fj.lastQuery()
	require.Equal(t, "factory-agent", q.Get("query.service_name"))
	require.JSONEq(t, `{"factory.work_order_id":"wo-1"}`, q.Get("query.attributes"))
	require.Equal(t, "/api/v3/traces", fj.last.Load().(*http.Request).URL.Path)
	require.Equal(t, http.MethodGet, fj.last.Load().(*http.Request).Method)
}

func TestAgentRunsFallsBackToChatSpansForModelAndTokens(t *testing.T) { // spec: S42-1
	tr := map[string]any{"traceID": "abc123", "spans": []map[string]any{
		span("s1", "", "invoke_agent", startUS, 1000, tags("gen_ai.operation.name", "invoke_agent", "error", "x")),
		span("s2", "s1", "chat", startUS, 1000, append(tags("gen_ai.operation.name", "chat", "gen_ai.request.model", "llama3"),
			tag{"key": "gen_ai.usage.prompt_tokens", "value": float64(10)}, tag{"key": "gen_ai.usage.completion_tokens", "value": float64(4)})),
		span("s3", "s1", "chat", startUS+1, 1000, append(tags("gen_ai.operation.name", "chat"),
			tag{"key": "gen_ai.usage.prompt_tokens", "value": float64(5)}, tag{"key": "gen_ai.usage.completion_tokens", "value": float64(1)})),
	}}
	tr["spans"].([]map[string]any)[0]["tags"] = append(tags("gen_ai.operation.name", "invoke_agent"),
		tag{"key": "otel.status_code", "value": "ERROR"})
	out := decodeRuns(t, get(agentServer(t, newFakeJaeger(t, tr)).Handler(), "/v1/runs/wo-1/agent"))
	require.Len(t, out.Invocations, 1)
	inv := out.Invocations[0]
	require.Equal(t, "llama3", inv.Model)
	require.EqualValues(t, 15, *inv.InputTokens)
	require.EqualValues(t, 5, *inv.OutputTokens)
	require.Equal(t, "error", inv.Outcome)
	require.Empty(t, inv.ToolCalls)
}

func TestAgentRunsNeverReturnsContent(t *testing.T) { // spec: S42-2
	rec := get(agentServer(t, newFakeJaeger(t, agentTrace())).Handler(), "/v1/runs/wo-1/agent")
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	for _, secret := range []string{
		"PROMPT-SECRET-TEXT", "COMPLETION-SECRET-TEXT", "sk-planted-123", "FILE-CONTENT-SECRET", "TOOL-RESULT-SECRET",
		"go.mod", ".env", "/etc/passwd", "gen_ai.prompt", "arguments",
	} {
		require.NotContains(t, body, secret)
	}
	require.Contains(t, body, "[redacted]") // the content-looking tool name
}

func TestAgentRunsDegradesWithAReason(t *testing.T) { // spec: S42-3
	closed := newFakeJaeger(t)
	closed.srv.Close()
	bad500 := newFakeJaeger(t)
	bad500.status = http.StatusInternalServerError
	badJSON := newFakeJaeger(t)
	badJSON.status = http.StatusOK
	badJSON.raw = "{not json"
	redirect := newFakeJaeger(t)
	redirect.status = http.StatusFound

	for _, c := range []struct {
		name   string
		fj     *fakeJaeger
		off    bool
		reason string
		links  bool
	}{
		{"not configured", nil, true, "jaeger not configured", false},
		{"unreachable", closed, false, "jaeger unreachable", true},
		{"http 500", bad500, false, "jaeger error", true},
		{"redirect not followed", redirect, false, "jaeger error", true},
		{"invalid json", badJSON, false, "jaeger response invalid", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := agentServer(t, c.fj)
			if c.off {
				s.JaegerQueryURL = ""
			}
			rec := get(s.Handler(), "/v1/runs/wo-1/agent")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			out := decodeRuns(t, rec)
			require.Equal(t, "degraded", out.Status)
			require.Equal(t, c.reason, out.Reason)
			require.NotNil(t, out.Invocations)
			require.Empty(t, out.Invocations)
			require.Equal(t, c.links, out.JaegerURL != "")
			// Audit still answers: cost and the agent.completed runs.
			require.NotNil(t, out.Cost.AgentUSD)
			require.Len(t, out.AuditRuns, 1)
			require.Contains(t, rec.Body.String(), `"invocations":[]`)
		})
	}

	t.Run("no audit sink", func(t *testing.T) {
		s := agentServer(t, nil)
		s.Audit = nil
		out := decodeRuns(t, get(s.Handler(), "/v1/runs/wo-1/agent"))
		require.Equal(t, "degraded", out.Status)
		require.Nil(t, out.Cost.AgentUSD)
		require.Equal(t, "audit sink unavailable", out.Cost.Reason)
	})
}

func TestAgentRunsUnknownWorkOrderIs404(t *testing.T) { // spec: S42-4
	fj := newFakeJaeger(t, agentTrace())
	rec := get(agentServer(t, fj).Handler(), "/v1/runs/nope/agent")
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.EqualValues(t, 0, fj.hits.Load(), "Jaeger must not be queried for an unknown Work Order")
}

func TestAgentRunsLookupIsBounded(t *testing.T) { // spec: S42-5
	t.Run("limit parameter", func(t *testing.T) {
		for _, c := range []struct {
			query string
			code  int
			limit string
		}{
			{"", 200, "20"},
			{"?limit=5", 200, "5"},
			{"?limit=50", 200, "50"},
			{"?limit=0", 400, ""},
			{"?limit=51", 400, ""},
			{"?limit=abc", 400, ""},
		} {
			fj := newFakeJaeger(t)
			rec := get(agentServer(t, fj).Handler(), "/v1/runs/wo-1/agent"+c.query)
			require.Equal(t, c.code, rec.Code, c.query)
			if c.code == 200 {
				q := fj.lastQuery()
				require.Equal(t, c.limit, q.Get("query.search_depth"))
				start, end := q.Get("query.start_time_min"), q.Get("query.start_time_max")
				require.NotEmpty(t, start)
				require.NotEmpty(t, end)
				require.NotEqual(t, start, end, "lookback window")
			} else {
				require.EqualValues(t, 0, fj.hits.Load())
			}
		}
	})

	t.Run("timeout", func(t *testing.T) {
		old := jaegerTimeout
		jaegerTimeout = 100 * time.Millisecond
		t.Cleanup(func() { jaegerTimeout = old })
		fj := newFakeJaeger(t, agentTrace())
		fj.delay = 5 * time.Second
		began := time.Now()
		out := decodeRuns(t, get(agentServer(t, fj).Handler(), "/v1/runs/wo-1/agent"))
		require.Less(t, time.Since(began), 2*time.Second)
		require.Equal(t, "degraded", out.Status)
		require.Equal(t, "jaeger timeout", out.Reason)
	})

	t.Run("body cap", func(t *testing.T) {
		fj := newFakeJaeger(t)
		fj.status = http.StatusOK
		fj.raw = `{"data":[],"pad":"` + strings.Repeat("x", maxJaegerBody+10) + `"}`
		out := decodeRuns(t, get(agentServer(t, fj).Handler(), "/v1/runs/wo-1/agent"))
		require.Equal(t, "jaeger response invalid", out.Reason)
	})

	t.Run("more invocations than limit are cut", func(t *testing.T) {
		var traces []map[string]any
		for i := range 4 {
			id := fmt.Sprintf("t%d", i)
			traces = append(traces, map[string]any{"traceID": id, "spans": []map[string]any{
				span("a"+id, "", "invoke_agent", startUS+int64(i)*1000, 1000, tags("gen_ai.operation.name", "invoke_agent")),
			}})
		}
		out := decodeRuns(t, get(agentServer(t, newFakeJaeger(t, traces...)).Handler(), "/v1/runs/wo-1/agent?limit=2"))
		require.Len(t, out.Invocations, 2)
		require.True(t, out.Truncated)
		// The newest two, oldest first.
		require.Equal(t, "t2", out.Invocations[0].TraceID)
		require.Equal(t, "t3", out.Invocations[1].TraceID)
	})

	t.Run("tool names per invocation are capped", func(t *testing.T) {
		spans := []map[string]any{span("s1", "", "invoke_agent", startUS, 1000, tags("gen_ai.operation.name", "invoke_agent"))}
		for i := range maxToolNames + 25 {
			spans = append(spans, span(fmt.Sprintf("x%d", i), "s1", "execute_tool t", startUS+int64(i), 1,
				tags("gen_ai.operation.name", "execute_tool", "gen_ai.tool.name", "read_file")))
		}
		tr := map[string]any{"traceID": "abc123", "spans": spans}
		inv := decodeRuns(t, get(agentServer(t, newFakeJaeger(t, tr)).Handler(), "/v1/runs/wo-1/agent")).Invocations[0]
		require.Len(t, inv.ToolCalls, maxToolNames)
		require.Equal(t, maxToolNames+25, inv.ToolCallCount)
	})
}

func TestAgentRunsDeepLinksUseTheBrowserFacingURL(t *testing.T) { // spec: S42-6
	fj := newFakeJaeger(t, agentTrace(), map[string]any{"traceID": "not-hex!", "spans": []map[string]any{
		span("z", "", "invoke_agent", startUS+1, 1, tags("gen_ai.operation.name", "invoke_agent"))}})
	s := agentServer(t, fj)
	s.JaegerUIURL = "https://jaeger.example.test/ui/"
	h := s.Handler()

	rec := get(h, "/v1/runs/wo-1/agent")
	out := decodeRuns(t, rec)
	require.Len(t, out.Invocations, 2)
	require.Equal(t, "https://jaeger.example.test/ui/trace/abc123", out.Invocations[0].TraceURL)
	require.Empty(t, out.Invocations[1].TraceURL, "non-hex trace id gets no link")
	require.True(t, strings.HasPrefix(out.JaegerURL, "https://jaeger.example.test/ui/search?"), out.JaegerURL)
	require.Contains(t, out.JaegerURL, "service=factory-agent")
	require.Contains(t, out.JaegerURL, "factory.work_order_id")
	require.NotContains(t, rec.Body.String(), fj.srv.URL, "the internal query URL never leaks")

	detailLink := func() string {
		rec := get(h, "/v1/workorders/wo-1")
		require.Equal(t, http.StatusOK, rec.Code)
		var detail getResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &detail))
		return detail.JaegerURL
	}
	require.Empty(t, detailLink(), "Work Order links are restricted to loopback")
	s.JaegerUIURL = "http://localhost:16686"
	require.Equal(t, decodeRuns(t, get(h, "/v1/runs/wo-1/agent")).JaegerURL, detailLink())

	// No UI URL or no query URL: no links, no dead anchors.
	s.JaegerUIURL = ""
	require.Empty(t, decodeRuns(t, get(h, "/v1/runs/wo-1/agent")).JaegerURL)
	require.Empty(t, detailLink())
	s.JaegerUIURL, s.JaegerQueryURL = "http://localhost:16686", ""
	require.Empty(t, detailLink())
}

func TestComposeKeepsJaegerQueryOnAnInternalNetwork(t *testing.T) { // spec: S42-7
	raw, err := os.ReadFile("../../deploy/local/docker-compose.yml")
	require.NoError(t, err)
	var c struct {
		Services map[string]struct {
			Networks    any               `yaml:"networks"`
			Environment map[string]string `yaml:"environment"`
			Ports       []string          `yaml:"ports"`
		} `yaml:"services"`
		Networks map[string]struct {
			Internal bool `yaml:"internal"`
		} `yaml:"networks"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &c))
	nets := func(svc string) map[string]bool {
		out := map[string]bool{}
		switch v := c.Services[svc].Networks.(type) {
		case []any:
			for _, n := range v {
				out[n.(string)] = true
			}
		case map[string]any:
			for n := range v {
				out[n] = true
			}
		}
		return out
	}
	require.True(t, c.Networks["obs"].Internal, "obs must be internal: no route out")
	fd, jg := nets("factoryd"), nets("jaeger")
	require.True(t, fd["obs"] && jg["obs"], "factoryd and jaeger share obs")
	for _, svc := range []string{"agent-upgrader", "ci-runner"} {
		require.False(t, nets(svc)["obs"], svc+" must not reach Jaeger")
	}
	// Every network factoryd is on is still internal: no new route out.
	for n := range fd {
		require.Truef(t, c.Networks[n].Internal, "factoryd network %q must be internal", n)
	}
	// The query goes direct, never through the egress proxy.
	for _, k := range []string{"NO_PROXY", "no_proxy"} {
		require.Contains(t, strings.Split(c.Services["factoryd"].Environment[k], ","), "jaeger")
	}
	// spec: S73-3
	require.Empty(t, c.Services["jaeger"].Ports, "Jaeger must not publish directly")
	var bindings []string
	for name, svc := range c.Services {
		for _, port := range svc.Ports {
			if strings.HasSuffix(port, ":16686") {
				require.Equal(t, "host-edge-otel", name)
				bindings = append(bindings, port)
			}
		}
	}
	require.Equal(t, []string{"127.0.0.1:16686:16686"}, bindings, "no new published port")
}
