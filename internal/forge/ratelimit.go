package forge

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.temporal.io/sdk/temporal"
)

// RateLimitedType is the Temporal application error type of a GitHub rate limit. It is retryable and
// carries NextRetryDelay; the response (an *HTTPError for REST calls) is its cause.
const RateLimitedType = "GitHubRateLimited"

const (
	minRateLimitWait = time.Second
	// maxRateLimitWait bounds every wait and retry delay. GitHub's primary window is one hour.
	maxRateLimitWait = 65 * time.Minute
	// rateLimitMargin is what must be left before the deadline after a wait, for the request itself.
	rateLimitMargin     = 30 * time.Second
	maxRateLimitResends = 3
)

// IsRateLimited reports whether err is a GitHub rate limit, including a 429 that names no wait.
func IsRateLimited(err error) bool {
	var ae *temporal.ApplicationError
	var he *HTTPError
	return errors.As(err, &ae) && ae.Type() == RateLimitedType || errors.As(err, &he) && he.Status == http.StatusTooManyRequests
}

// rateLimitWait reports whether a response is a rate limit and how long GitHub asks to wait (spec 292,
// following GitHub's REST rate limit documentation).
func rateLimitWait(status int, h http.Header, body []byte, now time.Time) (time.Duration, bool) {
	if status != http.StatusForbidden && status != http.StatusTooManyRequests {
		return 0, false
	}
	retryAfter, exhausted := h.Get("Retry-After"), h.Get("X-RateLimit-Remaining") == "0"
	if retryAfter == "" && !exhausted && !strings.Contains(strings.ToLower(string(body)), "secondary rate limit") {
		return 0, false
	}
	wait := time.Minute // GitHub's advice when it names no time
	if secs, err := strconv.ParseInt(retryAfter, 10, 64); err == nil {
		// Clamp before multiplying so a huge value cannot overflow into a short wait.
		wait = time.Duration(min(secs, int64(maxRateLimitWait/time.Second))) * time.Second
	} else if reset, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil && exhausted {
		wait = time.Unix(reset, 0).Sub(now)
	}
	return min(max(wait, minRateLimitWait), maxRateLimitWait), true
}

// statusError classifies a failed GitHub response: a rate limit is retryable after a delay, any other
// 4xx except 429 is non-retryable with type typ, and the rest are returned as cause.
func statusError(typ string, status int, h http.Header, body []byte, cause error) error {
	if wait, ok := rateLimitWait(status, h, body, time.Now()); ok {
		return temporal.NewApplicationErrorWithOptions(cause.Error(), RateLimitedType,
			temporal.ApplicationErrorOptions{Cause: cause, NextRetryDelay: wait})
	}
	if status >= 400 && status < 500 && status != http.StatusTooManyRequests {
		return NonRetryable(typ, cause)
	}
	return cause
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
