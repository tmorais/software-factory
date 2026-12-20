// Package selfruntime decides whether the local agent is a safe executor for self-hosting work
// (ADR-0025, spec 159): the agent process itself reports the model it will call, and only the
// local Ollama profile with the pinned model qualifies. Never falls back to a hosted model.
package selfruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	Provider = "ollama"
	ModelID  = "qwen3.8:27b"
)

// Evidence is the agent's /ping "model" section (agents/src/factory_agents/kit/models.py ModelConfig.evidence).
type Evidence struct {
	Provider   string `json:"provider"`
	ModelID    string `json:"model_id"`
	OllamaHost string `json:"ollama_host"`
}

var localHosts = map[string]bool{"localhost": true, "127.0.0.1": true, "::1": true, "host.docker.internal": true}

// Check is true only for the pinned provider, model and a local Ollama endpoint.
func (e Evidence) Check() error {
	if e.Provider != Provider {
		return fmt.Errorf("agent provider %q is not %s", e.Provider, Provider)
	}
	if e.ModelID != ModelID {
		return fmt.Errorf("agent model %q is not %s", e.ModelID, ModelID)
	}
	u, err := url.Parse(e.OllamaHost)
	if err != nil || u.Scheme != "http" || !localHosts[strings.ToLower(u.Hostname())] || u.Port() != "11434" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return errors.New("agent Ollama endpoint is not the local http host on port 11434")
	}
	return nil
}

// Fetch reads fresh evidence from the agent's /ping.
func Fetch(ctx context.Context, hc *http.Client, agentURL string) (Evidence, error) {
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(agentURL, "/")+"/ping", nil)
	if err != nil {
		return Evidence{}, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return Evidence{}, fmt.Errorf("agent ping: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Evidence{}, fmt.Errorf("agent ping: status %d", resp.StatusCode)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var body struct {
		Model *Evidence `json:"model"`
	}
	if json.Unmarshal(raw, &body) != nil || body.Model == nil {
		return Evidence{}, errors.New("agent reports no model evidence")
	}
	return *body.Model, nil
}

// Verify fetches fresh evidence and checks it.
func Verify(ctx context.Context, hc *http.Client, agentURL string) error {
	e, err := Fetch(ctx, hc, agentURL)
	if err != nil {
		return err
	}
	return e.Check()
}
