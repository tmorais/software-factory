package forge

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
)

type ghReply struct {
	status  int
	headers map[string]string
	body    string
}

var (
	ghOK        = ghReply{status: 200, body: `{"behind_by":3}`}
	ghSecondary = ghReply{status: 403, body: `{"message":"You have exceeded a secondary rate limit. Please wait."}`}
	ghForbidden = ghReply{status: 403, body: `{"message":"Resource not accessible by integration"}`,
		headers: map[string]string{"X-Accepted-GitHub-Permissions": "contents=write", "X-RateLimit-Remaining": "4999", "X-RateLimit-Reset": "9999999999"}}
)

func retryAfter(secs string) ghReply {
	return ghReply{status: 403, headers: map[string]string{"Retry-After": secs}, body: `{"message":"slow down"}`}
}

// scripted serves replies in order, repeating the last, and records waits instead of sleeping.
type scripted struct {
	gh    GitHub
	sent  int
	waits []time.Duration
}

func newScripted(t *testing.T, replies ...ghReply) *scripted {
	s := &scripted{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		r := replies[min(s.sent, len(replies)-1)]
		s.sent++
		for k, v := range r.headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(r.status)
		_, _ = w.Write([]byte(r.body))
	}))
	t.Cleanup(srv.Close)
	s.gh = GitHub{Base: srv.URL, Tokens: StaticToken("t"), Wait: func(_ context.Context, d time.Duration) error {
		s.waits = append(s.waits, d)
		return nil
	}}
	return s
}

func deadline(t *testing.T, d time.Duration) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

// converted is what Temporal records for an activity that returns err.
func converted(err error) (typ string, nonRetryable bool, delay time.Duration) {
	info := temporal.GetDefaultFailureConverter().ErrorToFailure(err).GetApplicationFailureInfo()
	return info.GetType(), info.GetNonRetryable(), info.GetNextRetryDelay().AsDuration()
}

func requireLimited(t *testing.T, err error, status int, delay time.Duration) {
	t.Helper()
	require.True(t, IsRateLimited(err), "%v", err)
	var he *HTTPError
	require.ErrorAs(t, err, &he)
	require.Equal(t, status, he.Status)
	typ, nonRetryable, got := converted(err)
	require.Equal(t, RateLimitedType, typ)
	require.False(t, nonRetryable)
	require.InDelta(t, delay, got, float64(2*time.Second))
}

// spec: S292-1
func TestPrimaryRateLimitIsWaitedOut(t *testing.T) {
	for _, status := range []int{403, 429} {
		reset := strconv.FormatInt(time.Now().Add(10*time.Minute).Unix(), 10)
		s := newScripted(t, ghReply{status: status, body: `{"message":"API rate limit exceeded"}`,
			headers: map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": reset}}, ghOK)
		n, err := s.gh.BehindBy(deadline(t, time.Hour), "o/r", "main", "abc")
		require.NoError(t, err)
		require.Equal(t, 3, n)
		require.Equal(t, 2, s.sent)
		require.Len(t, s.waits, 1)
		require.InDelta(t, 10*time.Minute, s.waits[0], float64(2*time.Second))
	}
}

// spec: S292-2
// spec: S292-9
func TestRateLimitThatDoesNotFitIsRetryableWithADelay(t *testing.T) {
	past := map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "1"}
	for _, tc := range []struct {
		name  string
		reply ghReply
		ctx   context.Context
		delay time.Duration
	}{
		{"retry-after, short deadline", retryAfter("60"), deadline(t, time.Minute), time.Minute},
		{"wait leaves no room for the request", retryAfter("45"), deadline(t, time.Minute), 45 * time.Second},
		{"no deadline", retryAfter("5"), context.Background(), 5 * time.Second},
		{"secondary message only", ghSecondary, deadline(t, 80*time.Second), time.Minute},
		{"429 with the message", ghReply{status: 429, body: ghSecondary.body}, context.Background(), time.Minute},
		{"huge value is capped", retryAfter("9223372036854775807"), deadline(t, 24*time.Hour), maxRateLimitWait},
		{"unreadable value", retryAfter("soon"), context.Background(), time.Minute},
		{"reset in the past", ghReply{status: 403, headers: past}, context.Background(), minRateLimitWait},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScripted(t, tc.reply, ghOK)
			_, err := s.gh.BehindBy(tc.ctx, "o/r", "main", "abc")
			requireLimited(t, err, tc.reply.status, tc.delay)
			require.Equal(t, 1, s.sent, "nothing is resent")
			require.Empty(t, s.waits)
		})
	}
}

// spec: S292-3
// spec: S292-9
func TestPermissionErrorsStayNonRetryable(t *testing.T) {
	s := newScripted(t, ghForbidden)
	_, err := s.gh.BehindBy(deadline(t, time.Hour), "o/r", "main", "abc")
	typ, nonRetryable, delay := converted(err)
	require.Equal(t, "GitHubClientError", typ)
	require.True(t, nonRetryable)
	require.Zero(t, delay)
	require.ErrorContains(t, err, "token lacks permission (GitHub accepts: contents=write)")
	require.Equal(t, 1, s.sent)

	// The rate-limit headers only count on 403 and 429: a merge refusal keeps its meaning.
	s = newScripted(t, ghReply{status: 405, headers: map[string]string{"X-RateLimit-Remaining": "0"}, body: "nope"})
	_, err = s.gh.MergePR(deadline(t, time.Hour), "o/r", 1, "abc", "t")
	typ, _, _ = converted(err)
	require.Equal(t, "GitHubClientError", typ)

	// A 429 without evidence stays a plain retryable error.
	s = newScripted(t, ghReply{status: 429, body: "busy"})
	_, err = s.gh.BehindBy(deadline(t, time.Hour), "o/r", "main", "abc")
	var ae *temporal.ApplicationError
	require.False(t, errors.As(err, &ae))
	require.Equal(t, 1, s.sent)
}

// spec: S292-4
func TestRateLimitWaitsAreBounded(t *testing.T) {
	s := newScripted(t, retryAfter("10"))
	_, err := s.gh.BehindBy(deadline(t, time.Hour), "o/r", "main", "abc")
	requireLimited(t, err, 403, 10*time.Second)
	require.Equal(t, 1+maxRateLimitResends, s.sent)
	require.Equal(t, []time.Duration{10 * time.Second, 20 * time.Second, 40 * time.Second}, s.waits)

	// The default wait ends with the context.
	s = newScripted(t, retryAfter("600"))
	s.gh.Wait = nil
	ctx, cancel := context.WithCancel(deadline(t, time.Hour))
	time.AfterFunc(50*time.Millisecond, cancel)
	_, err = s.gh.BehindBy(ctx, "o/r", "main", "abc")
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, s.sent)
}

// spec: S292-6
func TestBeforeResendStopsTheResend(t *testing.T) {
	s := newScripted(t, retryAfter("1"), ghOK)
	stop := errors.New("killed")
	s.gh.BeforeResend = func(context.Context) error { return stop }
	_, err := s.gh.MergePR(deadline(t, time.Hour), "o/r", 1, "abc", "t")
	require.Equal(t, stop, err)
	require.Equal(t, 1, s.sent)
}

// spec: S292-8
func TestTokenExchangeRateLimit(t *testing.T) {
	key := testKey(t)
	source := func(s *scripted) *AppTokenSource {
		return &AppTokenSource{AppID: "1", InstallationID: "2", Key: key, Base: s.gh.Base}
	}
	exchange := newScripted(t, retryAfter("20"), ghReply{status: 201, body: `{"token":"tok","expires_at":"2999-01-01T00:00:00Z"}`})
	api := newScripted(t, ghOK)
	api.gh.Tokens = source(exchange)
	_, err := api.gh.BehindBy(deadline(t, time.Hour), "o/r", "main", "abc")
	require.NoError(t, err)
	require.Equal(t, []time.Duration{20 * time.Second}, api.waits, "do waits, not the exchange")
	require.Equal(t, 2, exchange.sent)
	require.Equal(t, 1, api.sent)

	refused := newScripted(t, ghForbidden)
	_, err = source(refused).Token(context.Background())
	typ, nonRetryable, _ := converted(err)
	require.Equal(t, "GitHubAppAuthError", typ)
	require.True(t, nonRetryable)

	limited := newScripted(t, ghSecondary)
	_, err = source(limited).Token(context.Background())
	require.True(t, IsRateLimited(err))
}
