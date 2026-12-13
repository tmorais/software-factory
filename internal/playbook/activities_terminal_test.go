package playbook_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/playbook"
	"github.com/tmorais/software-factory/internal/workorder"
	"github.com/tmorais/software-factory/internal/workorder/storetest"
)

type failingStore struct{ workorder.Store }

var errStoreDown = errors.New("store down")

func (failingStore) Get(context.Context, string) (workorder.Record, error) {
	return workorder.Record{}, errStoreDown
}

func (failingStore) SetStatus(context.Context, string, workorder.Status, string) error {
	return errStoreDown
}

func terminalActivities(st workorder.Store, got *[]string) *playbook.Activities {
	a := &playbook.Activities{P: playbook.Ports{Store: st}}
	a.OnTerminal = func(_ context.Context, status, class string, _ time.Duration) {
		*got = append(*got, status+"/"+class)
	}
	return a
}

func seeded(t *testing.T) workorder.Store {
	t.Helper()
	st := workorder.NewMemoryStore()
	_, err := st.Create(context.Background(), storetest.Fixture("wo-t"))
	require.NoError(t, err)
	return st
}

func update(a *playbook.Activities, s workorder.Status) error {
	return a.UpdateStatus(context.Background(), playbook.StatusUpdate{WorkOrderID: "wo-t", Status: s})
}

// spec: S50-1
func TestOnTerminalFiresOnFirstTransition(t *testing.T) {
	var got []string
	a := terminalActivities(seeded(t), &got)
	require.NoError(t, update(a, workorder.StatusRunning))
	require.NoError(t, update(a, workorder.StatusLanded))
	require.Len(t, got, 1)
	require.Contains(t, got[0], "landed/")
}

// spec: S50-2
func TestOnTerminalNotRepeatedOnRetry(t *testing.T) {
	var got []string
	a := terminalActivities(seeded(t), &got)
	require.NoError(t, update(a, workorder.StatusLanded))
	require.NoError(t, update(a, workorder.StatusLanded))
	require.Len(t, got, 1)
}

// spec: S50-3
func TestOnTerminalIgnoresNonTerminal(t *testing.T) {
	var got []string
	a := terminalActivities(seeded(t), &got)
	require.NoError(t, update(a, workorder.StatusRunning))
	require.Empty(t, got)
}

// spec: S50-4
func TestOnTerminalStoreUnavailable(t *testing.T) {
	var got []string
	a := terminalActivities(failingStore{seeded(t)}, &got)
	require.NotPanics(t, func() {
		require.ErrorIs(t, update(a, workorder.StatusLanded), errStoreDown)
	})
	require.Empty(t, got)
}
