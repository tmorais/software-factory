// Command factoryd runs the Factory API and/or the playbook worker.
//
// Local dev runs both in one process so they share the in-memory Work Order
// store. In AWS they run as separate deployments on the factory-control EKS
// cluster, sharing the DynamoDB store (not built yet).
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	flagd "github.com/open-feature/go-sdk-contrib/providers/flagd/pkg"
	"github.com/open-feature/go-sdk/openfeature"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/tmorais/software-factory/internal/api"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/playbook/fakes"
	"github.com/tmorais/software-factory/internal/workorder"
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
		ciFailFirst  = flag.Int("fake-ci-fail-first", 1, "fake CI: fail this many check runs before passing (demo Auto-Fix)")
		fakeRisk     = flag.String("fake-risk", "low", "fake risk service level: low|medium|high")
	)
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	provider, err := flagd.NewProvider(flagd.WithHost(*flagdHost), flagd.WithPort(uint16(*flagdPort)))
	if err != nil {
		fatal(log, "flagd provider", err)
	}
	if err := openfeature.SetProviderAndWait(provider); err != nil {
		// Fail-closed: the checker will report killed while flagd is unreachable.
		log.Warn("flagd not ready; kill switch will fail closed", "err", err)
	}
	defer openfeature.Shutdown()

	tc, err := client.Dial(client.Options{HostPort: *temporalAddr, Namespace: *namespace, Logger: log})
	if err != nil {
		fatal(log, "temporal dial", err)
	}
	defer tc.Close()

	store := workorder.NewMemoryStore()

	if *runWorker {
		w := worker.New(tc, playbook.TaskQueue, worker.Options{})
		w.RegisterWorkflow(playbook.Workflow)
		w.RegisterActivity(&playbook.Activities{P: playbook.Ports{
			Kill:   killswitch.NewOpenFeatureChecker(openfeature.NewDefaultClient()),
			Agent:  &fakes.Agent{CostUSD: 4.5},
			CI:     &fakes.CI{FailFirst: *ciFailFirst},
			Risk:   fakes.Risk{Level: workorder.RiskLevel(*fakeRisk)},
			Lander: fakes.Lander{},
			Audit:  &fakes.Audit{Log: log},
			Store:  store,
		}})
		if err := w.Start(); err != nil {
			fatal(log, "worker start", err)
		}
		defer w.Stop()
		log.Info("worker started", "task_queue", playbook.TaskQueue)
	}

	if !*runAPI {
		<-ctx.Done()
		return
	}
	srv := &http.Server{
		Addr:              *addr,
		ReadHeaderTimeout: 5 * time.Second,
		Handler: (&api.Server{
			Store: store, Log: log, Now: time.Now,
			Runner: api.TemporalRunner{Client: tc, Config: playbook.DefaultConfig()},
		}).Handler(),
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
