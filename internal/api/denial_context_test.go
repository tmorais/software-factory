package api_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/api"
	"github.com/tmorais/software-factory/internal/intake"
	"github.com/tmorais/software-factory/internal/intake/intaketest"
	"github.com/tmorais/software-factory/internal/playbook"
)

type contextSink struct {
	err     error
	bounded bool
}

func (s *contextSink) Emit(ctx context.Context, _ playbook.AuditEvent) error {
	s.err = ctx.Err()
	_, s.bounded = ctx.Deadline()
	return s.err
}

// spec: S278-24
func TestDenialIsRecordedAfterTheClientIsGone(t *testing.T) {
	sink := &contextSink{}
	env := intaketest.NewEnv(intake.NewMemory(), nil)
	h := (&api.Server{
		Decisions:     api.DecisionAuth{OwnerSHA256: tokenDigest(ownerToken)},
		DecisionAudit: sink,
		Log:           slog.New(slog.NewTextHandler(io.Discard, nil)),
		Intake:        env.Service,
	}).Handler()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/candidates/x/decision", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.NoError(t, sink.err)
	require.True(t, sink.bounded, "the write has a timeout")
}
