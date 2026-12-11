package forge

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TokenSource hands out a GitHub credential per call (ADR-0014, step 4). Consumers ask for the token
// right before each API request or git command and never keep it, so an installation token that
// expires hourly is refreshed transparently.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// StaticToken is a fixed token (fine-grained PAT, the GITHUB_TOKEN fallback).
type StaticToken string

// Token implements TokenSource.
func (s StaticToken) Token(context.Context) (string, error) { return string(s), nil }

// tokenOf tolerates a nil source (no credential, e.g. tests against a fake server).
func tokenOf(ctx context.Context, ts TokenSource) (string, error) {
	if ts == nil {
		return "", nil
	}
	return ts.Token(ctx)
}

const (
	appJWTTTL        = 9 * time.Minute // GitHub allows at most 10
	appJWTBackdate   = 60 * time.Second
	appRefreshMargin = 5 * time.Minute
)

// AppTokenSource authenticates as a GitHub App installation: a short-lived RS256 JWT signed with the
// App's private key is exchanged for an installation access token, cached until ~5 minutes before
// it expires. Safe for concurrent use; concurrent callers share one exchange.
type AppTokenSource struct {
	AppID          string
	InstallationID string
	Key            *rsa.PrivateKey
	Base           string // API base, default https://api.github.com
	HTTP           *http.Client
	Now            func() time.Time // test hook

	mu      sync.Mutex
	token   string
	expires time.Time
}

// ParseAppKey parses an RSA private key in PKCS#1 ("RSA PRIVATE KEY") or PKCS#8 ("PRIVATE KEY") PEM.
// Errors never include key material.
func ParseAppKey(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("github app key: no PEM block found")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("github app key: neither PKCS#1 nor PKCS#8 RSA")
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("github app key: not an RSA key")
	}
	return rk, nil
}

func (a *AppTokenSource) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// CleanID trims whitespace and one pair of surrounding quotes (a common .env slip).
func CleanID(s string) string {
	return strings.Trim(strings.TrimSpace(s), "\"'")
}

// appIssuer returns the JWT "iss" value. GitHub requires the numeric App ID as a JSON integer; only a
// Client ID ("Iv1.…"/"Iv23…") is accepted as a string. Errors never echo the value.
func appIssuer(id string) (any, error) {
	id = CleanID(id)
	if n, err := strconv.ParseInt(id, 10, 64); err == nil && n > 0 {
		return n, nil
	}
	if strings.HasPrefix(id, "Iv") && len(id) > 3 {
		return id, nil
	}
	return nil, errors.New("github app id: want the numeric App ID or a Client ID (Iv…)")
}

// ValidateAppIDs checks the App ID and installation ID shapes so a bad value fails at startup.
func ValidateAppIDs(appID, installationID string) error {
	if _, err := appIssuer(appID); err != nil {
		return err
	}
	if n, err := strconv.ParseInt(CleanID(installationID), 10, 64); err != nil || n <= 0 {
		return errors.New("github app installation id: want a numeric installation ID")
	}
	return nil
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// JWT returns a signed App JWT: iat = now-60s (clock skew), exp = now+9min (GitHub allows 10), iss = app id.
func (a *AppTokenSource) JWT() (string, error) {
	now := a.now()
	hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	iss, err := appIssuer(a.AppID)
	if err != nil {
		return "", err
	}
	claims, _ := json.Marshal(map[string]any{
		"iat": now.Add(-appJWTBackdate).Unix(),
		"exp": now.Add(appJWTTTL).Unix(),
		"iss": iss,
	})
	signing := b64(hdr) + "." + b64(claims)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, a.Key, crypto.SHA256, sum[:])
	if err != nil {
		return "", fmt.Errorf("sign github app jwt: %w", err)
	}
	return signing + "." + b64(sig), nil
}

// Token returns a cached installation token, exchanging a fresh JWT when it is missing or within
// five minutes of expiry.
func (a *AppTokenSource) Token(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token != "" && a.now().Before(a.expires.Add(-appRefreshMargin)) {
		return a.token, nil
	}
	tok, exp, err := a.exchange(ctx)
	if err != nil {
		return "", err
	}
	a.token, a.expires = tok, exp
	return tok, nil
}

func (a *AppTokenSource) exchange(ctx context.Context) (string, time.Time, error) {
	jwt, err := a.JWT()
	if err != nil {
		return "", time.Time{}, err
	}
	base := a.Base
	if base == "" {
		base = "https://api.github.com"
	}
	url := strings.TrimRight(base, "/") + "/app/installations/" + CleanID(a.InstallationID) + "/access_tokens"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(nil))
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+jwt)
	client := a.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("github app token exchange: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		// The body is GitHub's error JSON (no secrets); the JWT is never echoed.
		e := fmt.Errorf("github app token exchange: %d %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			return "", time.Time{}, NonRetryable("GitHubAppAuthError", e)
		}
		return "", time.Time{}, e
	}
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Token == "" {
		return "", time.Time{}, errors.New("github app token exchange: malformed response")
	}
	return out.Token, out.ExpiresAt, nil
}
