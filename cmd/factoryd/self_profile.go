package main

import (
	"context"
	"errors"
	"time"

	"github.com/tmorais/software-factory/internal/api"
	"github.com/tmorais/software-factory/internal/selfruntime"
	"github.com/tmorais/software-factory/internal/telemetry"
)

// selfProbeAttempts gives a just-started agent container time to come up before factoryd decides
// not to poll the self-hosting queue (spec 159). The 409 at admission stays the safety net.
var selfProbeAttempts = 15

// selfModes adds the runtime evidence that adapter modes alone cannot give (ADR-0025): the GitHub
// credential githubTokens really selects, OTLP configuration, and the model the agent process
// itself reports. Any gap just withholds the self-hosting queue; ordinary queues are unaffected.
func selfModes(ctx context.Context, m api.AdapterModes, getenv func(string) string, ghAPI, agentURL string) api.AdapterModes {
	_, m.GitHubAuth, _ = githubTokens(getenv, ghAPI)
	m.OTLP = telemetry.EnabledIn(getenv)
	if m.Agent == "http" {
		for i := 0; i < selfProbeAttempts; i++ {
			e, err := selfruntime.Fetch(ctx, nil, agentURL)
			if err == nil { // reachable: the answer is final, retrying cannot fix a wrong model
				m.PinnedModel = e.Check() == nil
				break
			}
			select {
			case <-ctx.Done():
				return m
			case <-time.After(2 * time.Second):
			}
		}
	}
	return m
}

// selfModelCheck asks the agent for fresh model evidence at every self-hosting admission, so a
// restart onto another model after a valid startup is refused (spec 159). Without an HTTP agent
// there is nothing to verify and the admission fails closed.
func selfModelCheck(agentMode, agentURL string) func(context.Context) error {
	return func(ctx context.Context) error {
		if agentMode != "http" {
			return errors.New("agent is not http")
		}
		return selfruntime.Verify(ctx, nil, agentURL)
	}
}
