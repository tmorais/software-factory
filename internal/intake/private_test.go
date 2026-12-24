package intake_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/forge"

	"github.com/tmorais/software-factory/internal/intake"
	"github.com/tmorais/software-factory/internal/intake/intaketest"
)

// hooked runs a step at a fixed point of the publisher: before the lookup (the candidate is leased but
// not claimed) or before the create (claimed, the POST follows).
type hooked struct {
	intake.Issues
	beforeFind, beforeCreate func()
	findErr                  error
}

func (h *hooked) Find(ctx context.Context, repo, marker string, since time.Time) (int, bool, error) {
	if f := h.beforeFind; f != nil {
		h.beforeFind = nil
		f()
	}
	if h.findErr != nil {
		return 0, false, h.findErr
	}
	return h.Issues.Find(ctx, repo, marker, since)
}

func (h *hooked) Create(ctx context.Context, repo, title, body string) (int, error) {
	if f := h.beforeCreate; f != nil {
		h.beforeCreate = nil
		f()
	}
	return h.Issues.Create(ctx, repo, title, body)
}

func private(externalID string) intake.Signal {
	sig := intaketest.Signal(externalID, "export")
	sig.Private = true
	return sig
}

func requireWithdrawn(t *testing.T, e intaketest.Env, id string) {
	t.Helper()
	requireState(t, e, id, intake.StateNew, 0)
	c, _ := e.Candidate(t, id)
	require.True(t, c.Private)
	require.Nil(t, c.Approval)
	require.Len(t, e.Audit.Events("intake.approval-withdrawn"), 1)
}

func TestPrivateEvidenceBeforeTheClaimStopsThePublish(t *testing.T) { // spec: S278-22
	gh := &fakeGitHub{}
	h := &hooked{Issues: gh.client(t)}
	e := intaketest.NewEnv(intake.NewMemory(), h)
	id := approved(t, e)
	h.beforeFind = func() { e.Record(t, private("p1")) }
	require.NoError(t, e.Tick(context.Background()))
	require.Nil(t, h.beforeFind, "the evidence arrived during the publish")
	require.NoError(t, e.Tick(context.Background()))
	_, posts := gh.snapshot()
	require.Zero(t, posts)
	requireWithdrawn(t, e, id)
}

func TestPrivateEvidenceAfterTheClaimStillRecordsTheIssue(t *testing.T) { // spec: S278-22
	gh := &fakeGitHub{}
	h := &hooked{Issues: gh.client(t)}
	e := intaketest.NewEnv(intake.NewMemory(), h)
	id := approved(t, e)
	h.beforeCreate = func() { e.Record(t, private("p1")) }
	require.NoError(t, e.Tick(context.Background()))
	_, posts := gh.snapshot()
	require.Equal(t, 1, posts, "the request may already be sent")
	requireState(t, e, id, intake.StatePromoted, 1)
	c, _ := e.Candidate(t, id)
	require.True(t, c.Private)
	require.Empty(t, e.Audit.Events("intake.approval-withdrawn"))
}

func TestPrivateEvidenceAfterACrashStillRecordsTheIssue(t *testing.T) { // spec: S278-22, S278-7
	mem := intake.NewMemory()
	store := &crashStore{Store: mem}
	gh := &fakeGitHub{}
	gh.afterCreate = func() { store.crashed = true }
	h := &hooked{Issues: gh.client(t)}
	first := intaketest.NewEnv(store, h)
	id := approved(t, first)
	require.Error(t, first.Tick(context.Background()))
	gh.afterCreate = nil

	second := intaketest.NewEnv(mem, h)
	second.Record(t, private("p1"))
	// A lookup GitHub refuses says nothing about the create, so the approval is kept.
	h.findErr = &forge.HTTPError{Status: 403, Msg: "refused"}
	second.Clock.Advance(time.Hour)
	require.NoError(t, second.Tick(context.Background()))
	second.Record(t, private("p2"))
	requireState(t, second, id, intake.StateApproved, 0)
	h.findErr = nil
	second.Clock.Advance(time.Hour)
	require.NoError(t, second.Tick(context.Background()))
	requireState(t, second, id, intake.StatePromoted, 1)
	_, posts := gh.snapshot()
	require.Equal(t, 1, posts)
}

// A claimed create that made no issue is not retried once private evidence arrived.
func TestPrivateEvidenceAndACreateThatMadeNoIssue(t *testing.T) { // spec: S278-22
	for name, status := range map[string]int{"refused": 403, "unknown outcome": 502} {
		t.Run(name, func(t *testing.T) {
			gh := &fakeGitHub{createFail: status}
			h := &hooked{Issues: gh.client(t)}
			e := intaketest.NewEnv(intake.NewMemory(), h)
			id := approved(t, e)
			h.beforeCreate = func() { e.Record(t, private("p1")) }
			require.NoError(t, e.Tick(context.Background()))
			e.Clock.Advance(time.Hour)
			require.NoError(t, e.Tick(context.Background()))
			require.NoError(t, e.Tick(context.Background()))
			_, posts := gh.snapshot()
			require.Equal(t, 1, posts, "no second create")
			requireWithdrawn(t, e, id)
		})
	}
}

func TestPrivateEvidenceOnAPromotedCandidate(t *testing.T) { // spec: S278-22
	gh := &fakeGitHub{}
	e := intaketest.NewEnv(intake.NewMemory(), gh.client(t))
	id := approved(t, e)
	require.NoError(t, e.Tick(context.Background()))
	before, posts := gh.snapshot()
	e.Record(t, private("p1"))
	require.NoError(t, e.Tick(context.Background()))
	after, again := gh.snapshot()
	require.Equal(t, before, after)
	require.Equal(t, posts, again)
	requireState(t, e, id, intake.StatePromoted, 1)
	c, _ := e.Candidate(t, id)
	require.True(t, c.Private)
}
