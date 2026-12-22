package forge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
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
func TestGitErrorHidesProxyCredentials(t *testing.T) {
	// git echoes the whole URL when an unencoded "/" or "#" in the password makes it look like a path.
	for _, proxy := range []string{
		"http://bob:s3cr/etpw@proxy.invalid:3128",
		"bob:s3cr#etpw@proxy.invalid:3128",
		"http:///bob:s3cretpw@proxy.invalid",
	} {
		t.Run(proxy, func(t *testing.T) {
			clearProxyEnv(t)
			t.Setenv("HTTPS_PROXY", proxy)
			_, err := bareRepo(t).Run(context.Background(), "fetch", "https://github.invalid/o/r.git")
			require.ErrorContains(t, err, "***@proxy.invalid")
			for _, secret := range []string{"bob", "s3cr"} {
				require.NotContains(t, err.Error(), secret)
			}
		})
	}
	t.Run("user name only, prompt for password", func(t *testing.T) {
		clearProxyEnv(t)
		url, _ := proxyStub(t, http.StatusProxyAuthRequired)
		t.Setenv("https_proxy", "http://bob@"+url[len("http://"):])
		_, err := bareRepo(t).Run(context.Background(), "fetch", "https://github.invalid/o/r.git")
		require.ErrorContains(t, err, "***@127.0.0.1")
		require.NotContains(t, err.Error(), "bob")
	})
}

// spec: S237-3
func TestRedactProxyPercentEncodedPassword(t *testing.T) {
	clearProxyEnv(t)
	t.Setenv("HTTP_PROXY", "http://bob:p%40ss@proxy.invalid:3128")
	require.Equal(t, "*** and ***, http://***@proxy.invalid",
		redactProxy("p%40ss and p@ss, http://bob:p%40ss@proxy.invalid"))
}
