// Package selfruntime decides whether the local agent is a safe executor for self-hosting work
// (ADR-0025, spec 159): the agent process itself reports the model it will call, and only the
// pinned Anthropic model reached through the model gateway qualifies. No fallback to another
// provider, model or endpoint.
package selfruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	Provider = "anthropic"
	ModelID  = "claude-sonnet-5-6"
	// Endpoint is the model gateway's origin, the only place the agent may send model calls.
	Endpoint = "http://model-gateway:8088"
)

// Evidence is the agent's /ping "model" section (agents/src/factory_agents/kit/models.py ModelConfig.evidence).
type Evidence struct {
	Provider string `json:"provider"`
	ModelID  string `json:"model_id"`
	BaseURL  string `json:"base_url"`
}

// Check is true only for the pinned provider, model and endpoint. The agent publishes a bare
// origin (empty when its URL is unsupported), so the endpoint must match exactly.
func (e Evidence) Check() error {
	if e.Provider != Provider {
		return fmt.Errorf("agent provider %q is not %s", e.Provider, Provider)
	}
	if e.ModelID != ModelID {
		return fmt.Errorf("agent model %q is not %s", e.ModelID, ModelID)
	}
	if e.BaseURL != Endpoint {
		return errors.New("agent model endpoint is not the model gateway " + Endpoint)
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
