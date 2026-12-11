// Package storetest is the contract every workorder.Store must pass. The
// memory store and the Postgres store (local-profile step 7) both run it, so
// the semantics the API and the playbook rely on cannot drift between them.
package storetest

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/workorder"
)

// Factory returns an empty Store. Each call must be isolated from the others.
type Factory func(t *testing.T) workorder.Store

// Fixture returns a Work Order whose JSON round trip is lossless (UTC
// CreatedAt, nil or non-empty slices), so stores that serialize can be
// compared field by field.
func Fixture(id string) workorder.WorkOrder {
	return workorder.WorkOrder{
		SchemaVersion: workorder.SchemaVersion,
		ID:            id,
		Tenant:        workorder.Tenant{Org: "payments", Team: "ledger", Project: "settlement-svc"},
		Target:        workorder.Target{Repo: "acme/settlement-svc", BaseBranch: "main"},
		WorkClass:     workorder.ClassDependencyUpgrade,
		AutonomyLevel: workorder.A3,
		IntentRef:     "aidlc://intent/42",
		Plan:          workorder.Plan{Units: []string{"bump x"}, VerificationCommand: "make verify"},
		Policy: workorder.Policy{
			RiskCeiling:    workorder.RiskLow,
			ForbiddenPaths: []string{"infra/prod/**"},
			Budget:         workorder.Budget{Tier: "$", MaxUSD: 40.5},
		},
		Evidence:   workorder.Evidence{AuditShards: []string{"s3://audit/1"}},
		Provenance: workorder.Provenance{RequestedBy: workorder.RequestSource("signal"), Principal: "agent://factory/upgrader@ledger"},
		CreatedAt:  time.Date(2026, 12, 11, 10, 30, 0, 123456789, time.UTC),
	}
}

type step struct {
	status workorder.Status
	runID  string
}

// Run executes the Store contract against stores built by newStore.
func Run(t *testing.T, newStore Factory) {
	ctx := context.Background()

	t.Run("CreateThenGet", func(t *testing.T) {
		s := newStore(t)
		before := time.Now().Add(-time.Second)
		rec, err := s.Create(ctx, Fixture("wo-1"))
		require.NoError(t, err)
		require.Equal(t, workorder.StatusAccepted, rec.Status)
		require.Empty(t, rec.RunID)
		require.Equal(t, Fixture("wo-1"), rec.WorkOrder)
		require.True(t, rec.UpdatedAt.After(before), "UpdatedAt %v", rec.UpdatedAt)

		got, err := s.Get(ctx, "wo-1")
		require.NoError(t, err)
		requireSameRecord(t, rec, got)
	})

	t.Run("DuplicateCreateConflicts", func(t *testing.T) {
		s := newStore(t)
		_, err := s.Create(ctx, Fixture("wo-dup"))
		require.NoError(t, err)
		require.NoError(t, s.SetStatus(ctx, "wo-dup", workorder.StatusRunning, "run-1"))
		_, err = s.Create(ctx, Fixture("wo-dup"))
		require.ErrorIs(t, err, workorder.ErrConflict)

		got, err := s.Get(ctx, "wo-dup")
		require.NoError(t, err)
		require.Equal(t, workorder.StatusRunning, got.Status, "a rejected Create must not reset the record")
		require.Equal(t, "run-1", got.RunID)
	})

	t.Run("ConcurrentCreateOneWins", func(t *testing.T) {
		s := newStore(t)
		const n = 8
		var ok, conflict atomic.Int32
		var wg sync.WaitGroup
		for range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := s.Create(ctx, Fixture("wo-race"))
				switch {
				case err == nil:
					ok.Add(1)
				case errors.Is(err, workorder.ErrConflict):
					conflict.Add(1)
				default:
					t.Errorf("unexpected error: %v", err)
				}
			}()
		}
		wg.Wait()
		require.EqualValues(t, 1, ok.Load())
		require.EqualValues(t, n-1, conflict.Load())
	})

	t.Run("GetMissing", func(t *testing.T) {
		s := newStore(t)
		_, err := s.Get(ctx, "wo-nope")
		require.ErrorIs(t, err, workorder.ErrNotFound)
	})

	t.Run("SetStatusMissing", func(t *testing.T) {
		s := newStore(t)
		err := s.SetStatus(ctx, "wo-nope", workorder.StatusRunning, "run-1")
		require.ErrorIs(t, err, workorder.ErrNotFound)
		_, err = s.Get(ctx, "wo-nope")
		require.ErrorIs(t, err, workorder.ErrNotFound, "SetStatus must not create a record")
	})

	t.Run("SetStatus", func(t *testing.T) {
		tests := []struct {
			name      string
			steps     []step
			wantState workorder.Status
			wantRunID string
		}{
			{"sets run id", []step{{workorder.StatusRunning, "run-1"}}, workorder.StatusRunning, "run-1"},
			{"empty run id keeps previous", []step{{workorder.StatusRunning, "run-1"}, {workorder.StatusLanded, ""}}, workorder.StatusLanded, "run-1"},
			{"non-empty run id overwrites", []step{{workorder.StatusRunning, "run-1"}, {workorder.StatusRunning, "run-2"}}, workorder.StatusRunning, "run-2"},
			{"status only", []step{{workorder.StatusFailed, ""}}, workorder.StatusFailed, ""},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				s := newStore(t)
				rec, err := s.Create(ctx, Fixture("wo-s"))
				require.NoError(t, err)
				for _, st := range tc.steps {
					require.NoError(t, s.SetStatus(ctx, "wo-s", st.status, st.runID))
				}
				got, err := s.Get(ctx, "wo-s")
				require.NoError(t, err)
				require.Equal(t, tc.wantState, got.Status)
				require.Equal(t, tc.wantRunID, got.RunID)
				require.Equal(t, Fixture("wo-s"), got.WorkOrder, "SetStatus must not touch the Work Order")
				require.False(t, got.UpdatedAt.Before(rec.UpdatedAt), "UpdatedAt went backwards: %v < %v", got.UpdatedAt, rec.UpdatedAt)
			})
		}
	})

	t.Run("RecordsAreIndependent", func(t *testing.T) {
		s := newStore(t)
		_, err := s.Create(ctx, Fixture("wo-a"))
		require.NoError(t, err)
		_, err = s.Create(ctx, Fixture("wo-b"))
		require.NoError(t, err)
		require.NoError(t, s.SetStatus(ctx, "wo-a", workorder.StatusHalted, "run-a"))
		b, err := s.Get(ctx, "wo-b")
		require.NoError(t, err)
		require.Equal(t, workorder.StatusAccepted, b.Status)
		require.Empty(t, b.RunID)
	})
}

func requireSameRecord(t *testing.T, want, got workorder.Record) {
	t.Helper()
	require.Equal(t, want.WorkOrder, got.WorkOrder)
	require.Equal(t, want.Status, got.Status)
	require.Equal(t, want.RunID, got.RunID)
	require.True(t, want.UpdatedAt.Equal(got.UpdatedAt), "UpdatedAt: Create returned %v, Get returned %v", want.UpdatedAt, got.UpdatedAt)
}
