package pgstore_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/api"
	"github.com/tmorais/software-factory/internal/killswitch"
	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/wocompile"
	"github.com/tmorais/software-factory/internal/workorder"
	"github.com/tmorais/software-factory/internal/workorder/pgstore"
	"github.com/tmorais/software-factory/internal/workorder/storetest"
)

const sandbox = "tmorais/factory-sandbox"

type spyRunner struct{ starts atomic.Int32 }

func (*spyRunner) SelfHostingReady(context.Context) bool { return true }
func (r *spyRunner) Start(context.Context, workorder.WorkOrder) (string, error) {
	r.starts.Add(1)
	return "run", nil
}
func (*spyRunner) Decide(context.Context, string, playbook.HumanDecision) error { return nil }
func (*spyRunner) State(context.Context, string) (playbook.State, error) {
	return playbook.State{}, nil
}

// instance is one API process: its own pool, its own spy runner.
func instance(t *testing.T, cfgStore *pgstore.Store) (http.Handler, *spyRunner) {
	t.Helper()
	spy := &spyRunner{}
	s := &api.Server{
		Store: cfgStore, Runner: spy, Now: time.Now, SelfModel: func(context.Context) error { return nil },
		Decisions: ownerAuth,
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Adapters:  api.AdapterModes{Agent: "http", CI: "container", Risk: "rules", Lander: "github", Policy: "cedar", Store: "postgres", Audit: "postgres", GitHubAuth: "github-app", OTLP: true, PinnedModel: true},
	}
	return s.Handler(), spy
}

// body builds an in-profile self order (bugfix at A2 with the compiler safeguards), so admission
// validation accepts it and only the slot logic decides the outcome.
func body(t *testing.T, id, repo string) []byte {
	t.Helper()
	cfg := wocompile.DefaultConfig()
	wo := workorder.WorkOrder{
		SchemaVersion: workorder.SchemaVersion,
		ID:            id,
		Tenant:        cfg.Tenant,
		Target:        workorder.Target{Repo: repo, BaseBranch: cfg.BaseBranch},
		WorkClass:     workorder.ClassBugfix,
		AutonomyLevel: workorder.A2,
		IntentRef:     "aidlc/spaces/self/intent.md",
		Plan:          workorder.Plan{Units: []string{"unit-1"}, VerificationCommand: "make verify"},
		Policy: workorder.Policy{
			RiskCeiling:    workorder.RiskLow,
			ForbiddenPaths: slices.Concat(cfg.ForbiddenAlways, cfg.ForbiddenFirst),
			Budget:         workorder.Budget{Tier: cfg.BudgetTier, MaxUSD: cfg.BudgetUSD[workorder.ClassBugfix]},
		},
		Provenance: workorder.Provenance{RequestedBy: workorder.SourceHuman, Principal: cfg.Principal},
	}
	b, err := json.Marshal(wo)
	require.NoError(t, err)
	return b
}

type post struct {
	handler  http.Handler
	id, repo string
}

// race releases every post at once and returns status codes in input order.
func race(t *testing.T, posts ...post) []int {
	t.Helper()
	codes := make([]int, len(posts))
	var ready, wg sync.WaitGroup
	barrier := make(chan struct{})
	for i, p := range posts {
		ready.Add(1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			rr := httptest.NewRecorder()
			req := asOwner(httptest.NewRequest("POST", "/v1/workorders", bytes.NewReader(body(t, p.id, p.repo))))
			ready.Done()
			<-barrier
			p.handler.ServeHTTP(rr, req)
			codes[i] = rr.Code
		}()
	}
	ready.Wait()
	close(barrier)
	wg.Wait()
	return codes
}

func count(codes []int, code int) (n int) {
	for _, c := range codes {
		if c == code {
			n++
		}
	}
	return n
}

func selfRows(t *testing.T, cfgStore *pgstore.Store) int {
	t.Helper()
	recs, err := cfgStore.List(context.Background(), workorder.ListFilter{Limit: workorder.MaxListLimit})
	require.NoError(t, err)
	n := 0
	for _, r := range recs {
		if r.WorkOrder.Target.Repo != sandbox && r.WorkOrder.Target.Repo != sandbox+"-2" {
			n++
		}
	}
	return n
}

// spec: S109-5
// spec: S160-1
func TestSelfAdmissionRace(t *testing.T) {
	cfg := freshSchema(t)
	a, b := open(t, cfg), open(t, cfg) // two independent pools on one database
	ha, spyA := instance(t, a)
	hb, spyB := instance(t, b)
	starts := func() int { return int(spyA.starts.Load() + spyB.starts.Load()) }

	// Free slot: distinct IDs and case variants race, an unrelated target runs alongside.
	codes := race(t,
		post{ha, "wo-2026-000101", "tmorais/software-factory"},
		post{hb, "wo-2026-000102", "TMorais/Software-Factory"},
		post{hb, "wo-2026-000103", sandbox},
	)
	require.Equal(t, 1, count(codes[:2], http.StatusAccepted), codes)
	require.Equal(t, 1, count(codes[:2], http.StatusConflict), codes)
	require.Equal(t, http.StatusAccepted, codes[2], "an unrelated target is never blocked")
	require.Equal(t, 1, selfRows(t, a))
	require.Equal(t, 2, starts())
	winner := "wo-2026-000101"
	if codes[0] != http.StatusAccepted {
		winner = "wo-2026-000102"
	}

	// The slot stays held in every nonterminal state; both racers lose and nothing starts.
	for i, st := range []workorder.Status{workorder.StatusAccepted, workorder.StatusRunning, workorder.StatusAwaitingHuman} {
		require.NoError(t, a.SetStatus(context.Background(), winner, st, ""))
		codes = race(t,
			post{ha, fmt.Sprintf("wo-2026-0002%d1", i), "TMORAIS/SOFTWARE-FACTORY"},
			post{hb, fmt.Sprintf("wo-2026-0002%d2", i), "tmorais/software-factory"},
		)
		require.Equal(t, []int{http.StatusConflict, http.StatusConflict}, codes, "status %s", st)
		require.Equal(t, 1, selfRows(t, b))
		require.Equal(t, 2, starts())
	}

	// A duplicate ID keeps conflict semantics, also for an unrelated target.
	codes = race(t, post{ha, "wo-2026-000104", sandbox + "-2"}, post{hb, "wo-2026-000104", sandbox + "-2"})
	require.Equal(t, 1, count(codes, http.StatusAccepted), codes)
	require.Equal(t, 1, count(codes, http.StatusConflict), codes)
	dup := storetest.Fixture(winner)
	dup.Target.Repo = "TMorais/Software-Factory"
	_, err := b.Create(context.Background(), dup)
	require.ErrorIs(t, err, workorder.ErrConflict, "same ID keeps conflict semantics, not slot-busy")
}

// spec: S109-6
// spec: S160-2
func TestSelfRelease(t *testing.T) {
	ctx := context.Background()
	self := func(id, repo string) workorder.WorkOrder {
		wo := storetest.Fixture(id)
		wo.Target.Repo = repo
		return wo
	}
	for _, terminal := range []workorder.Status{workorder.StatusLanded, workorder.StatusHalted, workorder.StatusFailed, workorder.StatusRejected, workorder.StatusShadowCompleted} {
		t.Run(string(terminal), func(t *testing.T) {
			cfg := freshSchema(t)
			a, b := open(t, cfg), open(t, cfg)
			_, err := a.Create(ctx, self("wo-old", killswitch.DefaultSelfRepo))
			require.NoError(t, err)
			_, err = b.Create(ctx, self("wo-x", "TMorais/Software-Factory"))
			require.ErrorIs(t, err, workorder.ErrSlotBusy)

			require.NoError(t, a.SetStatus(ctx, "wo-old", workorder.StatusRunning, "run-1"))
			require.NoError(t, a.SetStatus(ctx, "wo-old", terminal, ""))

			// Exactly one of the racing fresh IDs takes the released slot.
			var won atomic.Int32
			var wg sync.WaitGroup
			for i, s := range []*pgstore.Store{a, b} {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if _, err := s.Create(ctx, self(fmt.Sprintf("wo-new-%d", i), "TMORAIS/software-factory")); err == nil {
						won.Add(1)
					}
				}()
			}
			wg.Wait()
			require.EqualValues(t, 1, won.Load())

			// Stale updates cannot reopen the released order or regress it.
			for _, stale := range []workorder.Status{workorder.StatusAccepted, workorder.StatusRunning, workorder.StatusAwaitingHuman} {
				require.NoError(t, a.SetStatus(ctx, "wo-old", stale, "run-late"))
				got, err := a.Get(ctx, "wo-old")
				require.NoError(t, err)
				require.Equal(t, terminal, got.Status)
			}
		})
	}

	t.Run("unrelated targets never contend", func(t *testing.T) {
		s := open(t, freshSchema(t))
		for i := range 3 {
			_, err := s.Create(ctx, self(fmt.Sprintf("wo-o-%d", i), sandbox))
			require.NoError(t, err)
		}
		_, err := s.Create(ctx, self("wo-self", killswitch.DefaultSelfRepo))
		require.NoError(t, err)
	})
}

// A deployment that already holds two active self orders must fail loudly, not lose rows.
// spec: S160-2
func TestSelfSlotMigrationRefusesCollisions(t *testing.T) {
	cfg := freshSchema(t)
	ctx := context.Background()
	first := open(t, cfg)
	first.Close()

	conn, err := pgx.ConnectConfig(ctx, cfg.ConnConfig)
	require.NoError(t, err)
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, `DROP INDEX work_orders_self_active; DELETE FROM schema_migrations WHERE version = 'migrations/0003_self_active.sql'`)
	require.NoError(t, err)
	for _, id := range []string{"wo-1", "wo-2"} {
		doc, _ := json.Marshal(storetest.Fixture(id))
		doc = bytes.Replace(doc, []byte("acme/settlement-svc"), []byte("TMorais/Software-Factory"), 1)
		_, err = conn.Exec(ctx, `INSERT INTO work_orders (id, work_order, status, run_id, updated_at) VALUES ($1, $2, 'running', '', now())`, id, doc)
		require.NoError(t, err)
	}

	_, err = pgstore.New(ctx, cfg.Copy())
	require.Error(t, err)
	var n int
	require.NoError(t, conn.QueryRow(ctx, `SELECT count(*) FROM work_orders`).Scan(&n))
	require.Equal(t, 2, n, "migration must not delete data")
}

// scriptRunner is a runner whose Start fails with err and whose FindRun answers found.
type scriptRunner struct {
	spyRunner
	err    error
	found  bool
	onCall func()
}

func (r *scriptRunner) Start(ctx context.Context, wo workorder.WorkOrder) (string, error) {
	r.starts.Add(1)
	if r.onCall != nil {
		r.onCall()
	}
	return "", r.err
}

func (r *scriptRunner) FindRun(context.Context, string) (string, bool, error) {
	return "run-9", r.found, nil
}

func scripted(t *testing.T, st *pgstore.Store, r api.Runner) http.Handler {
	t.Helper()
	return (&api.Server{
		Store: st, Runner: r, Now: time.Now, SelfModel: func(context.Context) error { return nil },
		Decisions: ownerAuth,
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Adapters:  api.AdapterModes{Agent: "http", CI: "container", Risk: "rules", Lander: "github", Policy: "cedar", Store: "postgres", Audit: "postgres", GitHubAuth: "github-app", OTLP: true, PinnedModel: true},
	}).Handler()
}

// A genuine refusal releases the slot even when the client cancels mid-request; the next fresh ID is admitted once.
// spec: S109-6
// spec: S160-2
func TestSelfRefusalFreesSlot(t *testing.T) {
	cfg := freshSchema(t)
	a, b := open(t, cfg), open(t, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	refuse := &scriptRunner{err: fmt.Errorf("invalid: %w", api.ErrStartRefused), onCall: cancel}
	rr := httptest.NewRecorder()
	scripted(t, a, refuse).ServeHTTP(rr, asOwner(httptest.NewRequestWithContext(ctx, "POST", "/v1/workorders", bytes.NewReader(body(t, "wo-2026-000301", "tmorais/software-factory")))))
	require.Equal(t, http.StatusBadGateway, rr.Code)
	got, err := a.Get(context.Background(), "wo-2026-000301")
	require.NoError(t, err)
	require.Equal(t, workorder.StatusFailed, got.Status, "released despite the cancelled request")

	hb, spyB := instance(t, b)
	codes := race(t, post{hb, "wo-2026-000302", "TMORAIS/software-factory"}, post{hb, "wo-2026-000303", "tmorais/software-factory"})
	require.Equal(t, 1, count(codes, http.StatusAccepted), codes)
	require.Equal(t, 1, count(codes, http.StatusConflict), codes)
	require.EqualValues(t, 1, spyB.starts.Load())
}

// A committed first attempt followed by a refused retry is an uncertain start: the row keeps its slot.
// spec: S109-6
// spec: S160-2
func TestSelfRetryRefusalKeepsSlot(t *testing.T) {
	cfg := freshSchema(t)
	a, b := open(t, cfg), open(t, cfg)
	runner := &scriptRunner{found: true, onCall: func() {
		require.NoError(t, a.SetStatus(context.Background(), "wo-2026-000401", workorder.StatusRunning, ""))
	}}
	runner.err = errors.New("retry after a committed attempt: permission denied")
	rr := httptest.NewRecorder()
	scripted(t, a, runner).ServeHTTP(rr, asOwner(httptest.NewRequest("POST", "/v1/workorders", bytes.NewReader(body(t, "wo-2026-000401", "tmorais/software-factory")))))
	require.Equal(t, http.StatusAccepted, rr.Code, rr.Body.String())
	got, err := a.Get(context.Background(), "wo-2026-000401")
	require.NoError(t, err)
	require.Equal(t, workorder.StatusRunning, got.Status)

	hb, spyB := instance(t, b)
	codes := race(t, post{hb, "wo-2026-000402", "tmorais/software-factory"})
	require.Equal(t, []int{http.StatusConflict}, codes)
	require.EqualValues(t, 0, spyB.starts.Load())
}

// The slot predicate must not follow the database locale: Turkish ICU lower("TMORAIS") is not "tmorais".
// spec: S109-5
// spec: S160-1
// spec: S181-1
func TestSelfSlotLocaleIndependent(t *testing.T) {
	dsn := os.Getenv(dsnEnv)
	if dsn == "" {
		t.Skipf("%s not set; run `make test-pg`", dsnEnv)
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close(ctx)) })
	name := fmt.Sprintf("sf_tr_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE template0 ENCODING 'UTF8' LOCALE_PROVIDER icu ICU_LOCALE 'tr-TR' LOCALE 'C'"); err != nil {
		t.Skipf("no ICU tr-TR database available: %v", err)
	}
	t.Cleanup(func() {
		_, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		require.NoError(t, err, "drop ICU database %s", name)
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	require.NoError(t, err)
	cfg.ConnConfig.Database = name
	s, err := pgstore.New(ctx, cfg)
	require.NoError(t, err)
	defer s.Close()

	probe, err := pgx.ConnectConfig(ctx, cfg.ConnConfig.Copy())
	require.NoError(t, err)
	defer probe.Close(ctx)
	var folded string
	require.NoError(t, probe.QueryRow(ctx, `SELECT lower('TMORAIS')`).Scan(&folded))
	if folded == "tmorais" {
		t.Skip("database lower() is not locale-sensitive here, so the test proves nothing")
	}
	wo := storetest.Fixture("wo-tr-1")
	wo.Target.Repo = "tmorais/software-factory"
	_, err = s.Create(ctx, wo)
	require.NoError(t, err)
	wo.ID, wo.Target.Repo = "wo-tr-2", "TMORAIS/SOFTWARE-FACTORY"
	_, err = s.Create(ctx, wo)
	require.ErrorIs(t, err, workorder.ErrSlotBusy)
}

var ownerToken = strings.Repeat("a", 64)

var ownerAuth = api.DecisionAuth{OwnerSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(ownerToken)))}

func asOwner(req *http.Request) *http.Request {
	req.Header.Set("Authorization", "Bearer "+ownerToken)
	return req
}
