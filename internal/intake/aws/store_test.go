package aws_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tmorais/software-factory/internal/intake"
	intakeaws "github.com/tmorais/software-factory/internal/intake/aws"
)

// The key shape the database wants is assembled here: scanners match it as a literal.
func keyID(c string) string { return "AKIA" + strings.Repeat(c, 16) }

func TestRefusesEndpointsThatAreNotLocal(t *testing.T) { // spec: S278-16
	for _, bad := range []string{
		"https://dynamodb.us-east-1.amazonaws.com", "http://dynamodb.us-east-1.amazonaws.com", "http://10.0.0.5:8000",
		"http://example.com:18080", "http://user:pass@localhost:18080", "http://localhost:18080/path",
		"http://localhost.evil.test:18080", "", "localhost:18080",
	} {
		_, err := intakeaws.New(intakeaws.Config{Endpoint: bad, KeyID: keyID("G"), Secret: "s"})
		require.Error(t, err, bad)
	}
	for _, ok := range []string{"http://intake-db:18080", "http://localhost:18080", "http://127.0.0.1:1", "http://[::1]:1"} {
		_, err := intakeaws.New(intakeaws.Config{Endpoint: ok, KeyID: keyID("G"), Secret: "s"})
		require.NoError(t, err, ok)
	}
	_, err := intakeaws.New(intakeaws.Config{Endpoint: "http://localhost:1"})
	require.Error(t, err, "no generated key")
}

func TestSignsWithTheGeneratedKeyOnly(t *testing.T) { // spec: S278-16
	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { proxied.Add(1) }))
	defer proxy.Close()

	planted, home := keyID("Z"), t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".aws"), 0o700))
	creds := "[default]\naws_access_key_id = " + planted + "\naws_secret_access_key = planted\n"
	require.NoError(t, os.WriteFile(filepath.Join(home, ".aws", "credentials"), []byte(creds), 0o600))
	for k, v := range map[string]string{
		"HOME": home, "AWS_ACCESS_KEY_ID": planted, "AWS_SECRET_ACCESS_KEY": "planted", "AWS_SESSION_TOKEN": "planted-session",
		"AWS_ENDPOINT_URL": proxy.URL, "AWS_ENDPOINT_URL_DYNAMODB": proxy.URL, "AWS_REGION": "eu-west-1",
		"HTTP_PROXY": proxy.URL, "http_proxy": proxy.URL, "HTTPS_PROXY": proxy.URL,
	} {
		t.Setenv(k, v)
	}
	var auth, token atomic.Value
	db := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth.Store(r.Header.Get("Authorization"))
		token.Store(r.Header.Get("X-Amz-Security-Token"))
		w.Header().Set("Content-Type", "application/x-amz-json-1.0")
		_, _ = io.WriteString(w, "{}")
	}))
	defer db.Close()

	s, err := intakeaws.New(intakeaws.Config{Endpoint: db.URL, KeyID: keyID("G"), Secret: "generated"})
	require.NoError(t, err)
	_, err = s.Get(context.Background(), "k", "a")
	require.ErrorIs(t, err, intake.ErrNotFound)
	require.Contains(t, auth.Load(), "Credential="+keyID("G")+"/")
	require.Contains(t, auth.Load(), "/us-east-1/dynamodb/")
	require.Empty(t, token.Load())
	require.Zero(t, proxied.Load())
}

func TestTransactionConflictIsAConflict(t *testing.T) { // spec: S278-18
	for name, tc := range map[string]struct {
		code     string
		conflict bool
	}{
		"transaction conflict": {"TransactionConflict", true},
		"condition lost":       {"ConditionalCheckFailed", true},
		"item too large":       {"ValidationError", false},
	} {
		t.Run(name, func(t *testing.T) {
			db := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/x-amz-json-1.0")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"__type":"com.amazonaws.dynamodb.v20120810#TransactionCanceledException",`+
					`"message":"cancelled","CancellationReasons":[{"Code":"None"},{"Code":"`+tc.code+`"}]}`)
			}))
			defer db.Close()
			s, err := intakeaws.New(intakeaws.Config{Endpoint: db.URL, KeyID: keyID("G"), Secret: "s"})
			require.NoError(t, err)
			err = s.Write(context.Background(), intake.Item{Partition: "k", ID: "a"}, intake.Item{Partition: "k", ID: "b"})
			require.Error(t, err)
			if tc.conflict {
				require.ErrorIs(t, err, intake.ErrConflict)
			} else {
				require.NotErrorIs(t, err, intake.ErrConflict)
			}
		})
	}
}
