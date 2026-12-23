# Harness and consumer integration

The router speaks the OpenAI Chat Completions API at
`http://<router>:8080/v1` (or `:8090/v1` privacy profile) with Bearer auth.
Point any harness at it with `OPENAI_BASE_URL` / `OPENAI_API_BASE` and
`OPENAI_API_KEY=<proxy token>`. Model requests only route to `QUALIFIED`
zero-cost bindings; everything else pauses with a clear 503/403.

## Verified in this environment (2026-12-17)

| Harness | Status | How |
|---|---|---|
| OpenCode v2.3.2 | **PASS** (real CLI against router + mock provider) | Custom provider in `opencode.jsonc` (see below), run with `opencode run --standalone --model mockrouter/mock-model ...` in an isolated config. Provenance header `X-Agent-Id: opencode-cli` arrived. |
| Oh My Pi / OMP v19.6.0 ("OmaiPi") | **PASS** (real CLI, isolated HOME) | `~/.omp/agent/models.yml` custom provider `api: openai-completions`, `authHeader: true`, `apiKey: MOCK_ROUTER_TOKEN`, run `omp -p --model mockrouter/mock-model ...`. |
| AppBlueprint GatewayProvider | **PASS** (HTTP contract via Node fetch) | `GET /v1/models` (Bearer) + `POST /v1/chat/completions`; response header `X-Approval-Status: PASSED` and `X-Used-Model` observed. Full AppBlueprint build/run still open (CSP needs router origin). |
| Direct HTTP + SSE client | **PASS** | Non-stream and SSE streaming with provenance headers; gate blocks before approval with 503/403. |
| Codex CLI 0.178.0 | **BLOCKED (official limitation)** | Rejects `wire_api = "chat"` ("no longer supported") and requires the OpenAI Responses API. The router exposes Chat Completions only. Use OpenCode/OMP/Prime Agent/AppBlueprint or add a Responses adapter. |
| Orca CLI | Pending | Orca orchestrates worker agents with their own model/account profiles; configure a worker profile/OpenAI-compatible provider to point at the router. CLI installed; no worker run against the router yet. |
| Prime Agent (RLM) | Pending | Current session harness. Its LLM provider is configured by the harness host, not via router env; use an OpenAI-compatible provider entry pointed at the router and attach `X-Agent-Id`/`X-Task-Id` headers. |
| Universal Agent Reviewer Skill | Not found locally | No standalone skill directory in the local inventory. Contract: call `/v1/chat/completions` with reviewer task headers and POST the review result to `/api/v1/provenance/actions` (`type: "review"`, `reviewer_results`). |
| AppBlueprint full run | Pending | HTTP contract verified; built app CSP (`connect-src`) must allow the router origin or use a loopback proxy. |

Reproduce all transport tests with `make build && python3 scripts/integration-test.py`.
Results JSON: `docs/integration/2026-12-17-results.json`.

## OpenCode custom provider (schema v2)

```jsonc
{
  "$schema": "https://opencode.ai/config.json",
  "model": "mockrouter/mock-model",
  "providers": {
    "mockrouter": {
      "name": "Free LLM Router",
      "env": ["FLR_TOKEN"],
      "package": "@opencode/ai/providers/openai-compatible",
      "settings": { "baseURL": "http://192.168.1.20:8080/v1" },
      "headers": { "X-Agent-Id": "opencode-cli", "X-Repository": "my-repo" },
      "models": { "model-id": { "name": "Approved model" } }
    }
  }
}
```

## Oh My Pi / OMP custom provider

`~/.omp/agent/models.yml`:

```yaml
providers:
  freellmrouter:
    baseUrl: http://192.168.1.20:8080/v1
    api: openai-completions
    authHeader: true
    apiKey: FLR_TOKEN
    models:
      - id: model-id
        name: Approved model
        contextWindow: 128000
        maxTokens: 8192
```

Use `omp -p --model freellmrouter/model-id "..."`. The key can be an env-var
name. Add provenance headers where your harness supports custom HTTP headers
(OMP minimal `models.yml` does not currently set them; records still capture
the client User-Agent and repository from the request).

## Codex CLI

Codex CLI 0.178.0 only supports `wire_api = "responses"` for custom providers.
The router does not implement `/v1/responses`; using Codex CLI directly is
therefore **not supported** by this router version. Keep `config.toml`
unchanged (current local setup uses ChatGPT auth with `gpt-6.1-terra`).

## Prime Agent / Orca / generic OpenAI clients

```bash
export OPENAI_BASE_URL=http://192.168.1.20:8080/v1
export OPENAI_API_KEY=<proxy token>
```

Use a specific approved model ID or a strategy name. Strategies (`auto`,
`coding`, ...) only rank approved zero-cost models; if none exist the request
pauses with 503 `no_approved_models`. Every response carries
`X-Used-Provider`, `X-Used-Model`, `X-Approval-Status`, `X-Request-Id`.

## AppBlueprint

The existing consumer branch `feature/free-llm-router-provider` uses
`GatewayProvider` (`src/ai/gateway.ts`): Bearer token, `GET /v1/models`,
`POST /v1/chat/completions`, non-streaming. The integration test reproduces
that exact flow and passed. For production, pin a specific approved model ID
(no auto routing) and allow the router origin in the app's CSP.

## Reviewer workflow

1. Task analysis and implementation use approved bindings; headers carry
   `X-Agent-Id`, `X-Session-Id`, `X-Task-Id`, `X-Parent-Task-Id`, `X-Repository`,
   `X-Git-Worktree`, `X-Commit`.
2. Automated tests run deterministically (not an LLM gate).
3. Review uses a different approved model family than implementation; reviewers
   must also be `QUALIFIED`.
4. Review results, test results and the code-change commit are posted to
   `/api/v1/provenance/actions` (`type: "review"`, `"test_run"`, `"code_change"`).
5. A failed review cannot be overridden without a new review record naming the
   approver, reason and evidence; the router's approval store history keeps the
   status transitions.
