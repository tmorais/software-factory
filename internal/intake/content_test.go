package intake_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/forge"
	"github.com/tmorais/software-factory/internal/intake"
	"github.com/tmorais/software-factory/internal/intake/intaketest"
)

func approve(t *testing.T, e intaketest.Env, id, body string) error {
	t.Helper()
	c, _ := e.Candidate(t, id)
	d := intaketest.Approval()
	d.Body, d.Revision = body, c.Revision
	_, err := e.Decide(context.Background(), id, d)
	return err
}

func TestInvisibleFormatCharactersAreRejected(t *testing.T) { // spec: S278-25
	e := intaketest.NewEnv(intake.NewMemory(), nil)
	id := e.Record(t, intaketest.Signal("e1", ""))
	var rejected intake.RejectedError
	for name, body := range map[string]string{
		"bidi override":     "see \u202egnp.exe",
		"bidi isolate":      "a \u2066b\u2069",
		"zero width space":  "a\u200bb",
		"joiner in a word":  "ad\u200dmin",
		"joiner at the end": "👩\u200d",
		"byte order mark":   "\ufeffa",
		"tag characters":    "hello\U000e0041\U000e0042",
		"soft hyphen":       "ex\u00adport",
	} {
		require.ErrorAs(t, approve(t, e, id, body), &rejected, name)
		require.Equal(t, "format-characters", rejected.Rule, name)
	}

	// A secret split by something invisible is still reported as a secret, format character or not.
	for _, splitter := range []string{"\u200b", "\u200d", "\ufe0f", "\u034f"} {
		require.ErrorAs(t, approve(t, e, id, "key AKIA"+splitter+strings.Repeat("A", 16)), &rejected)
		require.NotEqual(t, "format-characters", rejected.Rule)
	}

	require.NoError(t, approve(t, e, id, "ship it 👩\u200d💻 🏳\ufe0f\u200d🌈 🧑🏽\u200d🚀 ação"))
}

// TestRedirectedCreateStaysInTheTarget: GitHub answering a create with a redirect creates nothing and
// is retried later, without a second repository ever receiving the text.
func TestRedirectedCreateStaysInTheTarget(t *testing.T) { // spec: S278-26
	gh := &fakeGitHub{}
	moved, elsewhere := true, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/elsewhere"):
			elsewhere++
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"number":1}`))
		case r.Method == http.MethodPost && moved:
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
		default:
			gh.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	e := intaketest.NewEnv(intake.NewMemory(),
		&intake.GitHubIssues{GH: forge.GitHub{Base: srv.URL, Tokens: forge.StaticToken("test")}})
	id := approved(t, e)

	require.NoError(t, e.Tick(context.Background()))
	require.Zero(t, elsewhere)
	requireState(t, e, id, intake.StateApproved, 0)

	moved = false
	e.Clock.Advance(time.Hour)
	require.NoError(t, e.Tick(context.Background()))
	requireState(t, e, id, intake.StatePromoted, 1)
	_, posts := gh.snapshot()
	require.Equal(t, 1, posts)
}

// TestLookupToleratesAHostClockAhead: the lookup asks GitHub for issues updated since well before the
// approval, so an issue stamped by a GitHub clock hours behind the host's is still found.
func TestLookupToleratesAHostClockAhead(t *testing.T) { // spec: S278-7
	gh := &fakeGitHub{}
	e := intaketest.NewEnv(intake.NewMemory(), gh.client(t))
	gh.updated = e.Clock.Now().Add(-23 * time.Hour)
	id := approved(t, e)
	gh.issues = []issue{{Number: 1, Body: intake.Marker(id), User: map[string]string{"login": appLogin}}}

	require.NoError(t, e.Tick(context.Background()))
	requireState(t, e, id, intake.StatePromoted, 1)
	_, posts := gh.snapshot()
	require.Zero(t, posts)
}
