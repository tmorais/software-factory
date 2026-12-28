// Command factoryd runs the Factory API and/or the playbook worker.
//
// Local dev runs both in one process so they share the Work Order store:
// in-memory by default, Postgres with -store=postgres (local-profile step 7).
// Audit events go to the logging fake by default, to the hash-chained Postgres
// table with -audit=postgres (local-profile step 8).
// In AWS they run as separate deployments on the factory-control EKS
// cluster, sharing the DynamoDB store (not built yet).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/open-feature/go-sdk/openfeature"
	"go.temporal.io/sdk/client"
	temporalotel "go.temporal.io/sdk/contrib/opentelemetry"
	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/worker"

	"github.com/tmorais/software-factory/internal/agenthttp"
	"github.com/tmorais/software-factory/internal/api"
	"github.com/tmorais/software-factory/internal/audit/pgaudit"
	"github.com/tmorais/software-factory/internal/cicontainer"
	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/intake"
	intakeaws "github.com/tmorais/software-factory/internal/intake/aws"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/killswitch/flagdprovider"
	"github.com/tmorais/software-factory/internal/lander"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	policycedar "github.com/tmorais/software-factory/internal/policy/cedar"
	"github.com/tmorais/software-factory/internal/queueview"
	"github.com/tmorais/software-factory/internal/risk/rules"
	"github.com/tmorais/software-factory/internal/telemetry"
	"github.com/tmorais/software-factory/internal/workorder"
	"github.com/tmorais/software-factory/internal/workorder/pgstore"
	"github.com/tmorais/software-factory/policies"
)

func main() {
	var (
		addr         = flag.String("addr", ":8080", "Factory API listen address")
		temporalAddr = flag.String("temporal", envOr("TEMPORAL_ADDRESS", "localhost:7233"), "Temporal frontend host:port")
		namespace    = flag.String("namespace", envOr("TEMPORAL_NAMESPACE", "default"), "Temporal namespace")
		flagdHost    = flag.String("flagd-host", envOr("FLAGD_HOST", "localhost"), "flagd host")
		flagdPort    = flag.Int("flagd-port", 8013, "flagd gRPC port")
		runAPI       = flag.Bool("api", true, "serve the Factory API")
		runWorker    = flag.Bool("worker", true, "run the playbook worker")
		ciFailFirst  = flag.Int("fake-ci-fail-first", 1, "fake CI: fail this many check runs before passing (demo Auto-Fix); 0 by default with real agents")
		agentMode    = flag.String("agent", defaultAgentMode(), "agent runner: hybrid | fake | http (real Strands agent + GitHub, ADR-0014)")
		agentURL     = flag.String("agent-url", envOr("AGENT_URL", "http://localhost:8090"), "agent base URL (AgentCore Runtime contract) for real agents")
		githubAPI    = flag.String("github-api", envOr("GITHUB_API", "https://api.github.com"), "GitHub REST API base for real agents")
		wsRoot       = flag.String("workspace-root", envOr("WORKSPACE_ROOT", "/workspace"), "work trees shared with the agent (http or hybrid)")
		gitRoot      = flag.String("git-root", envOr("GIT_ROOT", "/var/lib/factory/git"), "git metadata, never shared with the agent (http or hybrid)")
		ciMode       = flag.String("ci", envOr("FACTORY_CI", "fake"), "CI: fake | container (verification_command in ci-runner + GitHub check runs, ADR-0014 step 5)")
		ciURL        = flag.String("ci-url", envOr("CI_URL", "http://localhost:8091"), "ci-runner base URL for hybrid or -ci=container")
		ciRoot       = flag.String("ci-root", envOr("CI_ROOT", "/ci"), "CI trees shared with ci-runner only (hybrid or -ci=container)")
		riskMode     = flag.String("risk", envOr("FACTORY_RISK", "fake"), "risk scorer: fake | rules (deterministic diff rules from GitHub, ADR-0014 step 10; needs -agent=http or hybrid)")
		landerMode   = flag.String("lander", envOr("FACTORY_LANDER", "fake"), "merge: fake | github (serial per-repo queue: update branch, re-verify, squash-merge, ADR-0014 step 6; needs -agent=http or hybrid; needs -risk=rules and -ci=container; slot lock in Postgres with -store=postgres)")
		policyMode   = flag.String("policy", envOr("FACTORY_POLICY", "legacy"), "policy gate: legacy (Go green-lane rule) | cedar (policies/*.cedar in process, ADR-0018)")
		fakeRisk     = flag.String("fake-risk", "low", "fake risk service level: low|medium|high (for -risk=fake)")
		storeMode    = flag.String("store", envOr("FACTORY_STORE", "memory"), "Work Order store: memory | postgres (FACTORY_PG_DSN, ADR-0016)")
		pgDSN        = flag.String("pg-dsn", envOr("FACTORY_PG_DSN", "postgres://factory:factory@localhost:5432/factory?sslmode=disable"), "Postgres DSN for -store=postgres and -audit=postgres")
		temporalUI   = flag.String("temporal-ui", envOr("TEMPORAL_UI_URL", "http://localhost:8233"), "Temporal UI base URL for Factory Console links (browser-facing)")
		jaegerQuery  = flag.String("jaeger-query", envOr("JAEGER_QUERY_URL", ""), "Jaeger query API base URL factoryd reads agent traces from (internal network; empty = off, ADR-0019)")
		intakeMode   = flag.String("intake", envOr("FACTORY_INTAKE", "off"), "feedback intake: off | memory | dynamodb (spec 278; dynamodb needs FACTORY_INTAKE_DB_URL, _KEY_ID and _SECRET)")
		jaegerUI     = flag.String("jaeger-ui", envOr("JAEGER_UI_URL", "http://localhost:16686"), "Jaeger UI base URL Factory Console links (browser-facing)")
		auditMode    = flag.String("audit", envOr("FACTORY_AUDIT", "fake"), "audit sink: fake (log) | postgres (append-only hash-chained table, FACTORY_PG_DSN)")
	)
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	if err := checkAdapters(api.AdapterModes{CI: *ciMode, Risk: *riskMode, Lander: *landerMode}); err != nil {
		fatal(log, "adapter flags", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	provider, err := flagdprovider.New(*flagdHost, uint16(*flagdPort))
	if err != nil {
		fatal(log, "flagd provider", err)
	}
	if err := openfeature.SetProviderAndWait(provider); err != nil {
		// Fail-closed: every check reads flagd (no cache) and reports killed on an error or timeout.
		log.Warn("flagd not ready; kill switch will fail closed", "err", err)
	}
	defer openfeature.Shutdown()

	// OpenTelemetry is opt-in by OTEL_EXPORTER_OTLP_ENDPOINT (ADR-0019); otherwise no-op, offline.
	shutdownOTel, err := telemetry.Setup(ctx, log)
	if err != nil {
		fatal(log, "telemetry", err)
	}
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = shutdownOTel(sctx)
	}()
	clientOpts := client.Options{HostPort: *temporalAddr, Namespace: *namespace, Logger: log}
	if telemetry.Enabled() {
		// Workflow and activity spans become children of the starter's span and of each other.
		ti, err := temporalotel.NewTracingInterceptor(temporalotel.TracerOptions{})
		if err != nil {
			fatal(log, "temporal tracing interceptor", err)
		}
		clientOpts.Interceptors = []interceptor.ClientInterceptor{ti}
	}
	tc, err := client.Dial(clientOpts)
	if err != nil {
		fatal(log, "temporal dial", err)
	}
	defer tc.Close()

	store, closeStore, err := buildStore(ctx, log, *storeMode, *pgDSN)
	if err != nil {
		fatal(log, "work order store", err)
	}
	defer closeStore()

	audit, closeAudit, err := buildAudit(ctx, log, *auditMode, *pgDSN)
	if err != nil {
		fatal(log, "audit sink", err)
	}
	defer closeAudit()

	kill := killswitch.NewOpenFeatureChecker(openfeature.NewDefaultClient()).WithSelfRepo(envOr("FACTORY_SELF_REPO", ""))
	hybrid := &agenthttp.Hybrid{FrontierURL: envOr("FRONTIER_URL", "http://localhost:8092"), CI: &cicontainer.CI{RunnerURL: *ciURL, CIRoot: *ciRoot}}
	agent, err := buildAgent(log, audit, *agentMode, *agentURL, *githubAPI, *wsRoot, *gitRoot, hybrid, kill)
	if err != nil {
		fatal(log, "agent runner", err)
	}
	if realAgent(*agentMode) && !flagSet("fake-ci-fail-first") {
		*ciFailFirst = 0 // a made-up CI failure would send the real agent on a pointless auto-fix
	}
	ci, err := buildCI(log, *ciMode, *agentMode, *ciURL, *githubAPI, *ciRoot, *gitRoot, *ciFailFirst)
	if err != nil {
		fatal(log, "ci", err)
	}

	land, closeLander, err := buildLander(ctx, log, *landerMode, *agentMode, *githubAPI, *storeMode, *pgDSN, ci, kill)
	if err != nil {
		fatal(log, "lander", err)
	}
	defer closeLander()
	var queue queueview.Reader // read-only queue view; only where the worker runs the real lander
	if *runWorker {
		queue = wireQueue(land)
	}

	risk, err := buildRisk(log, *riskMode, *agentMode, *githubAPI, workorder.RiskLevel(*fakeRisk))
	if err != nil {
		fatal(log, "risk scorer", err)
	}

	gate, err := buildGate(log, *policyMode)
	if err != nil {
		fatal(log, "policy gate", err)
	}
	if *policyMode == "cedar" && *riskMode != "rules" {
		log.Warn("cedar gate without -risk=rules: no diff facts, so forbidden-paths, tests-weakened and verification-changed cannot fire")
	}

	modes := api.AdapterModes{
		Agent: *agentMode, CI: *ciMode, Risk: *riskMode, Lander: *landerMode,
		Policy: *policyMode, Store: *storeMode, Audit: *auditMode,
	}
	modes = selfModes(ctx, modes, os.Getenv, *githubAPI, *agentURL)
	if *runWorker {
		for _, taskQueue := range modes.WorkerQueues() {
			w := worker.New(tc, taskQueue, worker.Options{})
			w.RegisterWorkflow(playbook.Workflow)
			w.RegisterActivity(&playbook.Activities{P: playbook.Ports{
				Kill:   kill,
				Agent:  agent,
				CI:     ci,
				Risk:   risk,
				Lander: land,
				Audit:  audit,
				Store:  store,
				Gate:   gate,
			}, OnStatus: telemetry.WorkOrderCounter(), OnTerminal: telemetry.WorkOrderDuration()})
			if err := w.Start(); err != nil {
				fatal(log, "worker start", err)
			}
			defer w.Stop()
			log.Info("worker started", "task_queue", taskQueue)
		}
	}

	if !*runAPI {
		<-ctx.Done()
		return
	}
	inbox, err := buildIntake(ctx, log, *intakeMode, *githubAPI, audit, kill)
	if err != nil {
		fatal(log, "intake", err)
	}
	apiServer := &api.Server{
		Decisions:     api.DecisionAuth{OwnerSHA256: os.Getenv("FACTORY_DECISION_OWNER_SHA256"), ReviewerSHA256: os.Getenv("FACTORY_DECISION_REVIEWER_SHA256")},
		DecisionAudit: audit,
		Adapters:      modes,
		SelfModel:     selfModelCheck(*agentMode, *agentURL),
		Metrics:       telemetry.MetricsHandler(), OnCreated: telemetry.WorkOrderCreated(),
		Store: store, Log: log, Now: time.Now,
		Runner: api.TemporalRunner{Client: tc, Config: playbook.DefaultConfig()},
		// Read model and Factory Console (ADR-0015, local-profile step 14).
		Audit: auditReader(audit), Kill: kill, SelfRepo: envOr("FACTORY_SELF_REPO", ""), Probes: healthProbes(*agentMode, *agentURL, *ciMode, *ciURL),
		TemporalUIURL: *temporalUI, Namespace: *namespace, Queue: queue,
		JaegerQueryURL: *jaegerQuery, JaegerUIURL: *jaegerUI,
	}
	if inbox != nil {
		apiServer.Intake = inbox // a nil *intake.Service must not become a non-nil Inbox
		go inbox.Run(ctx)
	}
	srv := &http.Server{
		Addr:              *addr,
		ReadHeaderTimeout: 5 * time.Second,
		Handler:           apiServer.Handler(),
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("factory api listening", "addr", *addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fatal(log, "http", err)
	}
}

// buildIntake wires the feedback inbox (spec 278, ADR-0028); off returns nil. It fails startup
// rather than falling back: no GitHub credentials, no local database, or a target it may not use.
func buildIntake(ctx context.Context, log *slog.Logger, mode, ghAPI string, audit playbook.AuditSink, kill killswitch.Checker) (*intake.Service, error) {
	if mode == "off" {
		return nil, nil
	}
	if mode != "memory" && mode != "dynamodb" {
		return nil, fmt.Errorf("unknown -intake %q (off | memory | dynamodb)", mode)
	}
	var targets []string
	for _, t := range strings.Split(envOr("FACTORY_INTAKE_TARGETS", "tmorais/factory-sandbox"), ",") {
		if t = strings.TrimSpace(t); t == "" {
			continue
		}
		if strings.EqualFold(t, killswitch.DefaultSelfRepo) || strings.EqualFold(t, os.Getenv("FACTORY_SELF_REPO")) {
			return nil, errors.New("FACTORY_INTAKE_TARGETS may not name the factory's own repo before spec approval by digest exists (ADR-0028)")
		}
		targets = append(targets, t)
	}
	tokens, auth, err := githubTokens(os.Getenv, ghAPI)
	if err != nil {
		return nil, err
	}
	if tokens == nil {
		return nil, errors.New("-intake needs " + errNeedsGitHub)
	}
	var store intake.Store = intake.NewMemory()
	if mode == "dynamodb" {
		db, err := intakeaws.New(intakeaws.Config{Endpoint: os.Getenv("FACTORY_INTAKE_DB_URL"),
			KeyID: os.Getenv("FACTORY_INTAKE_DB_KEY_ID"), Secret: os.Getenv("FACTORY_INTAKE_DB_SECRET")})
		if err != nil {
			return nil, err
		}
		ectx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := db.Ensure(ectx); err != nil {
			return nil, err
		}
		store = db
	}
	s := intake.New(store, audit, kill, &intake.GitHubIssues{GH: forge.GitHub{Base: ghAPI, Tokens: tokens}}, targets, log)
	s.Observe = telemetry.IntakeObserver()
	log.Info("feedback intake enabled", "store", mode, "targets", targets, "github_auth", auth)
	return s, nil
}

// buildStore picks the Work Order store. Memory stays the default; postgres
// fails startup if the database is unreachable instead of falling back.
func buildStore(ctx context.Context, log *slog.Logger, mode, dsn string) (workorder.Store, func(), error) {
	switch mode {
	case "memory":
		return workorder.NewMemoryStore(), func() {}, nil
	case "postgres":
		octx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		s, err := pgstore.Open(octx, dsn)
		if err != nil {
			return nil, nil, err
		}
		log.Info("work order store: postgres")
		return s, s.Close, nil
	}
	return nil, nil, fmt.Errorf("unknown -store %q (memory | postgres)", mode)
}

// buildAudit picks the audit sink. The logging fake stays the default; postgres
// fails startup if the database is unreachable instead of falling back.
func buildAudit(ctx context.Context, log *slog.Logger, mode, dsn string) (playbook.AuditSink, func(), error) {
	switch mode {
	case "fake":
		return &fakes.Audit{Log: log}, func() {}, nil
	case "postgres":
		octx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		s, err := pgaudit.Open(octx, dsn)
		if err != nil {
			return nil, nil, err
		}
		s.Log = log
		log.Info("audit sink: postgres (hash-chained)")
		return s, s.Close, nil
	}
	return nil, nil, fmt.Errorf("unknown -audit %q (fake | postgres)", mode)
}

func defaultAgentMode() string { return envOr("FACTORY_AGENT", "hybrid") }

func realAgent(mode string) bool { return mode == "http" || mode == "hybrid" }
func buildAgent(log *slog.Logger, audit playbook.AuditSink, mode, url, ghAPI, wsRoot, gitRoot string, hybrid *agenthttp.Hybrid, kill agenthttp.KillSwitch) (playbook.AgentRunner, error) {
	switch mode {
	case "fake":
		return &fakes.Agent{CostUSD: 4.5}, nil
	case "http", "hybrid":
		if kill == nil {
			return nil, errors.New("real agent needs a kill switch")
		}
		if mode == "http" {
			hybrid = nil
		} else if hybrid == nil {
			return nil, errors.New("missing hybrid configuration")
		}
		tokens, auth, err := githubTokens(os.Getenv, ghAPI)
		if err != nil {
			return nil, err
		}
		if url == "" || tokens == nil {
			return nil, errors.New("real agent needs AGENT_URL and " + errNeedsGitHub)
		}
		log.Warn("real agent enabled; merge is a fake unless -lander=github (and CI unless -ci=container, risk unless -risk=rules): the PR stays open even when the workflow reports landed",
			"agent_url", url, "github_api", ghAPI, "github_auth", auth)
		return &agenthttp.Runner{
			Hybrid: hybrid, Kill: kill, AgentURL: url, Tokens: tokens, GitHubAPI: ghAPI,
			WorkspaceRoot: wsRoot, GitRoot: gitRoot, Log: log, Audit: audit,
			AgentToken: os.Getenv("FACTORY_AGENT_TOKEN"), // spec 298; unset -> the agent answers 401
		}, nil
	default:
		return nil, errors.New("-agent must be hybrid, fake or http, got " + mode)
	}
}

// buildRisk picks the risk scorer. The fake stays the default; rules scores the real diff of the
// head SHA, so like -ci=container it needs real commits (http or hybrid).
func buildRisk(log *slog.Logger, mode, agentMode, ghAPI string, fakeLevel workorder.RiskLevel) (playbook.RiskScorer, error) {
	switch mode {
	case "fake":
		return fakes.Risk{Level: fakeLevel}, nil
	case "rules":
		if !realAgent(agentMode) {
			return nil, errors.New("-risk=rules needs -agent=http or hybrid: fake agent SHAs are not real commits")
		}
		tokens, auth, err := githubTokens(os.Getenv, ghAPI)
		if err != nil {
			return nil, err
		}
		if tokens == nil {
			return nil, errors.New("-risk=rules needs " + errNeedsGitHub)
		}
		log.Info("rules risk scorer enabled", "github_api", ghAPI, "github_auth", auth)
		return rules.New(rules.GitHubDiff{GH: forge.GitHub{Base: ghAPI, Tokens: tokens}}), nil
	default:
		return nil, errors.New("-risk must be fake or rules, got " + mode)
	}
}

// checkAdapters rejects flag combinations before anything is contacted: a real merge needs a real
// risk score and real checks of the head it merges (P07, ADR-0014).
func checkAdapters(m api.AdapterModes) error {
	if m.Lander != "github" {
		return nil
	}
	var missing []string
	if m.Risk != "rules" {
		missing = append(missing, "-risk=rules (FACTORY_RISK=rules)")
	}
	if m.CI != "container" {
		missing = append(missing, "-ci=container (FACTORY_CI=container)")
	}
	if len(missing) > 0 {
		return errors.New("-lander=github needs " + strings.Join(missing, " and "))
	}
	return nil
}

// buildLander picks the merge port. fake stays default. github needs real commits (http or hybrid);
// checkAdapters has already required real risk and CI. The per-repo slot is a Postgres advisory lock when the store is
// Postgres (correct across several factoryd), else an in-process mutex (single worker only).
func buildLander(ctx context.Context, log *slog.Logger, mode, agentMode, ghAPI, storeMode, dsn string, ci playbook.CI, kill killswitch.Checker) (playbook.Lander, func(), error) {
	switch mode {
	case "fake":
		return fakes.Lander{}, func() {}, nil
	case "github":
		if !realAgent(agentMode) {
			return nil, nil, errors.New("-lander=github needs -agent=http or hybrid: fake agent PRs do not exist on GitHub")
		}
		tokens, auth, err := githubTokens(os.Getenv, ghAPI)
		if err != nil {
			return nil, nil, err
		}
		if tokens == nil {
			return nil, nil, errors.New("-lander=github needs " + errNeedsGitHub)
		}
		l := &lander.Lander{GitHubAPI: ghAPI, Tokens: tokens, CI: ci, Kill: kill, Log: log}
		if telemetry.Enabled() {
			l.Observe = telemetry.LanderObserver(l.LogMetrics) // histograms plus the default slog line
		}
		closeFn := func() {}
		if storeMode == "postgres" {
			octx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			pool, err := pgxpool.New(octx, dsn)
			if err != nil {
				return nil, nil, fmt.Errorf("lander lock pool: %w", err)
			}
			if err := pool.Ping(octx); err != nil {
				pool.Close()
				return nil, nil, fmt.Errorf("lander lock pool: %w", err)
			}
			l.Locker, closeFn = &lander.PGLocker{Pool: pool}, pool.Close
		}
		log.Warn("real lander enabled: green-lane PRs are squash-merged on GitHub", "github_api", ghAPI, "github_auth", auth, "slot_lock", map[bool]string{true: "postgres-advisory", false: "in-process"}[storeMode == "postgres"])
		return l, closeFn, nil
	default:
		return nil, nil, errors.New("-lander must be fake or github, got " + mode)
	}
}

// buildGate picks the policy gate. legacy (the in-code rule) stays the default; cedar evaluates the
// policy files embedded from /policies and fails startup if they do not parse.
func buildGate(log *slog.Logger, mode string) (playbook.PolicyGate, error) {
	switch mode {
	case "legacy":
		return playbook.LegacyGate{}, nil
	case "cedar":
		g, err := policycedar.New(policies.FS)
		if err != nil {
			return nil, err
		}
		log.Info("cedar policy gate enabled", "engine", policycedar.Engine)
		return g, nil
	default:
		return nil, errors.New("-policy must be legacy or cedar, got " + mode)
	}
}

// buildCI picks the CI port. container needs real commits, so it requires -agent=http.
func buildCI(log *slog.Logger, mode, agentMode, url, ghAPI, ciRoot, gitRoot string, failFirst int) (playbook.CI, error) {
	switch mode {
	case "fake":
		return &fakes.CI{FailFirst: failFirst}, nil
	case "container":
		if !realAgent(agentMode) {
			return nil, errors.New("-ci=container needs -agent=http or hybrid: fake agent SHAs are not real commits")
		}
		tokens, auth, err := githubTokens(os.Getenv, ghAPI)
		if err != nil {
			return nil, err
		}
		if url == "" || tokens == nil {
			return nil, errors.New("-ci=container needs CI_URL and " + errNeedsGitHub)
		}
		log.Info("container CI enabled", "ci_url", url, "github_auth", auth)
		return &cicontainer.CI{RunnerURL: url, Tokens: tokens, GitHubAPI: ghAPI, CIRoot: ciRoot, GitRoot: gitRoot, Log: log}, nil
	default:
		return nil, errors.New("-ci must be fake or container, got " + mode)
	}
}

// auditReader exposes the sink's read path to the console when it has one (Postgres and the fake do).
func auditReader(a playbook.AuditSink) api.AuditReader {
	r, _ := a.(api.AuditReader)
	return r
}

// healthProbes lists the HTTP components worth probing for the console System view: only the ones
// this process was configured to use, so a fake-only run does not show phantom "down" services.
func healthProbes(agentMode, agentURL, ciMode, ciURL string) []api.Probe {
	var ps []api.Probe
	if realAgent(agentMode) && agentURL != "" {
		ps = append(ps, api.Probe{Name: "agent", URL: strings.TrimRight(agentURL, "/") + "/ping"})
	}
	if agentMode == "hybrid" {
		ps = append(ps, api.Probe{Name: "frontier", URL: strings.TrimRight(envOr("FRONTIER_URL", "http://localhost:8092"), "/") + "/ping"})
	}
	if (ciMode == "container" || agentMode == "hybrid") && ciURL != "" {
		ps = append(ps, api.Probe{Name: "ci-runner", URL: strings.TrimRight(ciURL, "/") + "/ping"})
	}
	return ps
}

func flagSet(name string) bool {
	set := false
	flag.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func fatal(log *slog.Logger, msg string, err error) {
	log.Error(msg, "err", err)
	os.Exit(1)
}
