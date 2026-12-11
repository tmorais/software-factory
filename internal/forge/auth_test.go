package forge

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func testKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	return k
}

func TestParseAppKeyPKCS1AndPKCS8(t *testing.T) {
	k := testKey(t)
	p1 := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})
	der8, err := x509.MarshalPKCS8PrivateKey(k)
	require.NoError(t, err)
	p8 := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der8})
	for _, p := range [][]byte{p1, p8} {
		got, err := ParseAppKey(p)
		require.NoError(t, err)
		require.True(t, got.Equal(k))
	}
	_, err = ParseAppKey([]byte("not pem"))
	require.Error(t, err)
}

func TestJWTShapeAndClaims(t *testing.T) {
	k := testKey(t)
	now := time.Unix(1_700_000_000, 0)
	a := &AppTokenSource{AppID: "12345", InstallationID: "9", Key: k, Now: func() time.Time { return now }}
	jwt, err := a.JWT()
	require.NoError(t, err)
	parts := strings.Split(jwt, ".")
	require.Len(t, parts, 3)

	dec := func(s string) []byte {
		b, err := base64.RawURLEncoding.DecodeString(s)
		require.NoError(t, err)
		return b
	}
	var hdr map[string]string
	require.NoError(t, json.Unmarshal(dec(parts[0]), &hdr))
	require.Equal(t, map[string]string{"alg": "RS256", "typ": "JWT"}, hdr)

	var claims struct {
		Iat int64 `json:"iat"`
		Exp int64 `json:"exp"`
		Iss int64 `json:"iss"`
	}
	require.NoError(t, json.Unmarshal(dec(parts[1]), &claims))
	require.Equal(t, int64(12345), claims.Iss, "iss must be a JSON integer for a numeric App ID")
	require.Equal(t, now.Unix()-60, claims.Iat)
	require.LessOrEqual(t, claims.Exp-claims.Iat, int64(600), "GitHub rejects exp - iat > 10 min")
	require.Greater(t, claims.Exp, now.Unix())

	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	require.NoError(t, rsa.VerifyPKCS1v15(&k.PublicKey, crypto.SHA256, sum[:], dec(parts[2])))
}

type appFixture struct {
	srv   *httptest.Server
	calls atomic.Int32
	src   *AppTokenSource
	clock *time.Time
	mu    sync.Mutex
	ttl   time.Duration
}

func newAppFixture(t *testing.T) *appFixture {
	t.Helper()
	k := testKey(t)
	start := time.Unix(1_700_000_000, 0)
	f := &appFixture{clock: &start, ttl: time.Hour}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/app/installations/77/access_tokens", r.URL.Path)
		auth := r.Header.Get("Authorization")
		require.True(t, strings.HasPrefix(auth, "Bearer "))
		parts := strings.Split(strings.TrimPrefix(auth, "Bearer "), ".")
		require.Len(t, parts, 3)
		sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		require.NoError(t, rsa.VerifyPKCS1v15(&k.PublicKey, crypto.SHA256, sum[:], sig))
		n := f.calls.Add(1)
		f.mu.Lock()
		exp := f.clock.Add(f.ttl)
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"token": "ghs_" + string(rune('a'+n)), "expires_at": exp.UTC().Format(time.RFC3339)})
	}))
	t.Cleanup(f.srv.Close)
	f.src = &AppTokenSource{AppID: "1", InstallationID: "77", Key: k, Base: f.srv.URL, HTTP: f.srv.Client(),
		Now: func() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return *f.clock }}
	return f
}

func (f *appFixture) advance(d time.Duration) { f.mu.Lock(); *f.clock = f.clock.Add(d); f.mu.Unlock() }

func TestAppTokenCachedThenRefreshedBeforeExpiry(t *testing.T) {
	f := newAppFixture(t)
	ctx := context.Background()
	t1, err := f.src.Token(ctx)
	require.NoError(t, err)
	require.Equal(t, "ghs_b", t1)

	f.advance(54 * time.Minute) // 6 min left: still cached
	t2, err := f.src.Token(ctx)
	require.NoError(t, err)
	require.Equal(t, t1, t2)
	require.EqualValues(t, 1, f.calls.Load())

	f.advance(2 * time.Minute) // 4 min left: inside the 5 min margin, refresh
	t3, err := f.src.Token(ctx)
	require.NoError(t, err)
	require.NotEqual(t, t1, t3)
	require.EqualValues(t, 2, f.calls.Load())
}

func TestAppTokenConcurrentCallersShareOneExchange(t *testing.T) {
	f := newAppFixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.src.Token(context.Background())
			require.NoError(t, err)
		}()
	}
	wg.Wait()
	require.EqualValues(t, 1, f.calls.Load())
}

func TestAppTokenExchangeFailureIsNonRetryableOn4xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()
	a := &AppTokenSource{AppID: "1", InstallationID: "77", Key: testKey(t), Base: srv.URL}
	_, err := a.Token(context.Background())
	require.ErrorContains(t, err, "401")
	require.NotContains(t, err.Error(), "eyJ", "the JWT must never be echoed")
}

func TestGitHubClientUsesTokenSourcePerCall(t *testing.T) {
	f := newAppFixture(t)
	var seen []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"check_runs":[]}`))
	}))
	defer api.Close()
	gh := GitHub{Base: api.URL, Tokens: f.src}
	_, err := gh.CheckRuns(context.Background(), "o/r", "abc")
	require.NoError(t, err)
	f.advance(58 * time.Minute)
	_, err = gh.CheckRuns(context.Background(), "o/r", "abc")
	require.NoError(t, err)
	require.Equal(t, []string{"Bearer ghs_b", "Bearer ghs_c"}, seen)
}

func TestJWTIssuerEncodings(t *testing.T) {
	iss := func(id string) (json.RawMessage, error) {
		a := &AppTokenSource{AppID: id, InstallationID: "9", Key: testKey(t)}
		jwt, err := a.JWT()
		if err != nil {
			return nil, err
		}
		b, err := base64.RawURLEncoding.DecodeString(strings.Split(jwt, ".")[1])
		require.NoError(t, err)
		var c map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(b, &c))
		return c["iss"], nil
	}
	for id, want := range map[string]string{"12345": `12345`, ` "12345" `: `12345`, "Iv23abcDEF": `"Iv23abcDEF"`} {
		got, err := iss(id)
		require.NoError(t, err)
		require.Equal(t, want, string(got), id)
	}
	_, err := iss("my-app-slug")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "my-app-slug")
}

func TestValidateAppIDs(t *testing.T) {
	require.NoError(t, ValidateAppIDs("123", "456"))
	require.NoError(t, ValidateAppIDs("Iv1.abc", "'456'"))
	for _, c := range [][2]string{{"slug", "456"}, {"123", "abc"}, {"", "1"}, {"123", ""}, {"0", "1"}} {
		require.Error(t, ValidateAppIDs(c[0], c[1]), c)
	}
}
