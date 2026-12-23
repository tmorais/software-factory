package forge

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// spec: S278-7, S278-8. The lookup pages through every state and trusts only the factory's own issue.
func TestFindIssueByMarkerAndAuthor(t *testing.T) {
	const marker = "<!-- m -->"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "all", r.URL.Query().Get("state"))
		if r.URL.Query().Get("page") == "1" {
			var page []string
			for i := range 100 {
				page = append(page, fmt.Sprintf(`{"number":%d,"body":null,"user":{"login":"app[bot]"}}`, i+1))
			}
			fmt.Fprintf(w, "[%s]", strings.Join(page, ","))
			return
		}
		fmt.Fprintf(w, `[{"number":101,"body":%[1]q,"user":{"login":"other"}},
			{"number":102,"body":%[1]q,"user":{"login":"app[bot]"},"pull_request":{}},
			{"number":103,"body":"quoted %[2]s inline","user":{"login":"app[bot]"}},
			{"number":104,"body":"text\r\n\r\n%[2]s","user":{"login":"app[bot]"}}]`, marker, marker)
	}))
	defer srv.Close()
	g := GitHub{Base: srv.URL, Tokens: StaticToken("t")}
	n, found, err := g.FindIssue(context.Background(), "o/r", "app[bot]", marker, time.Now())
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, 104, n)
}

func TestLoginOfAnAppIsItsBot(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/app", r.URL.Path)
		require.True(t, strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ey"), "the App JWT")
		fmt.Fprint(w, `{"slug":"factory"}`)
	}))
	defer srv.Close()
	g := GitHub{Base: srv.URL, Tokens: &AppTokenSource{AppID: "1", InstallationID: "2", Key: key, Base: srv.URL}}
	login, err := g.Login(context.Background())
	require.NoError(t, err)
	require.Equal(t, "factory[bot]", login)
}
