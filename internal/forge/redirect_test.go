package forge

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// spec: S278-26
func TestIssueWritesDoNotFollowRedirects(t *testing.T) {
	for _, code := range []int{301, 302, 303, 307, 308} {
		followed := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/elsewhere" {
				followed++
				_, _ = w.Write([]byte(`{"number":1}`))
				return
			}
			http.Redirect(w, r, "/elsewhere", code)
		}))
		g := GitHub{Base: srv.URL, Tokens: StaticToken("test")}
		_, err := g.CreateIssue(context.Background(), "o/r", "t", "b")
		var he *HTTPError
		require.True(t, errors.As(err, &he), "create: %d", code)
		require.Equal(t, code, he.Status)
		require.Error(t, g.AddLabel(context.Background(), "o/r", 1, "bugfix"))
		require.Zero(t, followed, "%d", code)
		srv.Close()
	}
}
