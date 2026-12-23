# Spec 243: Ollama context size

| Field | Value |
|---|---|
| Issue | #243 |
| Pillar / ADR | P03 / ADR-0014 |
| Status | Implemented |

## Problem
The factory sent Ollama an output limit (8,192) but no context size, so the server used its own default, seen as
4,096 tokens for prompt plus answer. Agent runs were cut off with `MaxTokensReachedException` (issue #243,
rehearsal of #116). The owner approved the fix at 16,384 tokens in the coordinator session on 2026-12-22.

## Scope
- **In:** every Ollama request from `build_model` carries `options.num_ctx`; the Compose agent gets the same setting.
- **Out:** model, prompts, retries, budgets, timeouts and hosted providers. The host Ollama server is not configured.

## Contract
- `FACTORY_MODEL_CONTEXT_TOKENS`: integer, default `16384`, prompt plus output. Read only when
  `FACTORY_MODEL_PROVIDER=ollama`; it must be larger than `FACTORY_MODEL_MAX_TOKENS` (default `8192`), otherwise
  `ModelConfigError`. So `FACTORY_MODEL_MAX_TOKENS` of 16384 or more now also needs a larger context.
- `ModelConfig.context_tokens: int = 16384`, sent as `OllamaModel(..., options={"num_ctx": ...})`.
- Compose `agent-upgrader` passes the variable (default `16384`); the self-hosting overlay inherits it.
- `/ping` evidence is unchanged.

## Scenarios

### S243-1: default context size
- **Given** provider `ollama` and no context setting
- **When** the agent's model sends a request
- **Then** `/api/chat` receives `options.num_ctx=16384` next to `options.num_predict=8192`
- **Test level:** unit (stub HTTP server)

### S243-2: override
- **Given** a context size larger than the output limit
- **When** the model sends a request
- **Then** `options.num_ctx` is that value
- **Test level:** unit (stub HTTP server)

### S243-3: invalid value
- **Given** provider `ollama` and a value that is not an integer, or not larger than the output limit
- **When** the configuration is read
- **Then** `ModelConfigError` names `FACTORY_MODEL_CONTEXT_TOKENS`
- **Test level:** unit

### S243-4: hosted providers
- **Given** provider `anthropic` or `bedrock`
- **When** the context setting is invalid or smaller than the output limit
- **Then** the configuration is the same as without it
- **Test level:** unit

### S243-5: the container receives the setting
- **Given** the local Compose stack, with or without the self-hosting overlay
- **When** it is rendered
- **Then** `agent-upgrader` has `FACTORY_MODEL_CONTEXT_TOKENS`, default `16384`, or the env-file value
- **Test level:** unit (rendered Compose; skipped without Docker)

## Non-functional
A larger context uses more memory: issue #243 measured 17.59 GB loaded at 4,096 and 17.76 GB at 16,384 on the
rehearsal machine, with more of the model off the GPU. Speed was not measured. Strands also reports the value as
`context_window_limit`; no factory agent enables a feature that acts on it.

## Open questions
None.
