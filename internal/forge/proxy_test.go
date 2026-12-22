package forge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

var proxyNames = []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy"}

// clearProxyEnv unsets every proxy variable so the developer's machine cannot change a result.
func clearProxyEnv(t *testing.T) {
	t.Helper()
	for _, k := range proxyNames {
		t.Setenv(k, "") // registers the restore
		require.NoError(t, os.Unsetenv(k))
	}
}

func bareRepo(t *testing.T) Git {
	t.Helper()
	g := Git{GitDir: t.TempDir()}
	_, err := g.Run(context.Background(), "init", "--quiet", "--bare")
	require.NoError(t, err)
	return g
}

// proxyStub records each request and answers with status; it never forwards anything.
func proxyStub(t *testing.T, status int) (url string, seen func() []*http.Request) {
	t.Helper()
	var mu sync.Mutex
	var got []*http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Clone(context.Background()))
		mu.Unlock()
		if status == http.StatusProxyAuthRequired {
			w.Header().Set("Proxy-Authenticate", `Basic realm="stub"`)
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []*http.Request {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
}

// spec: S237-1
func TestGitFetchGoesThroughProxy(t *testing.T) {
	clearProxyEnv(t)
	url, seen := proxyStub(t, http.StatusForbidden)
	t.Setenv("HTTPS_PROXY", url)
	g := bareRepo(t)
	g.Tokens = StaticToken("test-token-123")

	_, err := g.Run(context.Background(), "fetch", "--quiet", "https://github.invalid/o/r.git", "main")
	require.Error(t, err)

	reqs := seen()
	require.NotEmpty(t, reqs, "git did not use the proxy: %v", err)
	require.Equal(t, http.MethodConnect, reqs[0].Method)
	require.Equal(t, "github.invalid:443", reqs[0].Host)
	require.Empty(t, reqs[0].Header.Get("Authorization"))
}

// spec: S237-2
func TestGitEnvPassesOnlyProxyVariables(t *testing.T) {
	clearProxyEnv(t)
	t.Setenv("ALL_PROXY", "http://all.invalid:1")
	t.Setenv("GIT_SSL_NO_VERIFY", "1")
	clean := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.TempDir(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=software-factory",
		"GIT_AUTHOR_EMAIL=factory@users.noreply.github.com",
		"GIT_COMMITTER_NAME=software-factory",
		"GIT_COMMITTER_EMAIL=factory@users.noreply.github.com",
	}
	require.Equal(t, clean, Git{}.env(""))

	want := slices.Clone(clean)
	for _, k := range proxyNames {
		v := "value-of-" + k
		if k == "no_proxy" {
			v = "" // set but empty is still passed on
		}
		t.Setenv(k, v)
		want = append(want, k+"="+v)
	}
	require.ElementsMatch(t, want, Git{}.env(""))
}

// spec: S237-3
func TestGitErrorWithheldWhenProxyHasCredentials(t *testing.T) {
	stub, _ := proxyStub(t, http.StatusProxyAuthRequired)
	host := strings.TrimPrefix(stub, "http://")
	// git decodes and re-encodes userinfo before printing it, so these never appear as configured.
	for name, proxy := range map[string]string{
		"plus in user":          "http://bob+ci@" + host,
		"token as user":         "http://AbC+dEf=@" + host,
		"backslash in user":     "http://CORP%5cbob@" + host,
		"at in user, plus, at":  "http://bob@corp.example:s3cr+et=pw@" + host,
		"at in user, slash":     "http://bob@corp.example:s3cr%2fetpw@" + host,
		"at in user, bang":      "http://bob@corp.example:s3cr!etpw@" + host,
		"malformed, slash":      "http://bob:s3cr/etpw@proxy.invalid:3128",
		"malformed, no scheme":  "bob:s3cr#etpw@proxy.invalid:3128",
		"malformed, three /":    "http:///bob:s3cretpw@proxy.invalid",
		"user and password set": "http://bob:s3cretpw@" + host,
	} {
		t.Run(name, func(t *testing.T) {
			clearProxyEnv(t)
			g := bareRepo(t)
			t.Setenv("https_proxy", proxy)
			_, err := g.Run(context.Background(), "fetch", "https://github.invalid/o/r.git")
			require.EqualError(t, err, "git fetch: exit status 128: git output withheld: the proxy URL has credentials")
		})
	}
}

// spec: S237-3
func TestGitErrorKeepsStderrWithoutProxyCredentials(t *testing.T) {
	clearProxyEnv(t)
	url, _ := proxyStub(t, http.StatusForbidden)
	t.Setenv("HTTPS_PROXY", url)
	t.Setenv("NO_PROXY", "user@internal.invalid") // not a proxy URL
	_, err := bareRepo(t).Run(context.Background(), "fetch", "https://github.invalid/o/r.git")
	require.ErrorContains(t, err, "CONNECT tunnel failed, response 403")
}
