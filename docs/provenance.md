# Provenance and traceability

Every inference request and every reported development action is written to an
append-only JSONL log (`proxy.provenance_path`, default
`$XDG_CONFIG_HOME/free-llm-proxy-router/provenance.jsonl`, mode 0600, rotated
to `.1` at 20 MB). Prompt and response content, Authorization headers, API
keys, tokens and passwords are never written.

## Inference records

Created automatically for `/v1/chat/completions` (success, streaming, cache
hit, blocked, exhausted, rejected). Harnesses attach identity with headers:

| Header | Field |
|---|---|
| `X-Agent-Id` | `agent_id` (responsible agent) |
| `X-Agent-Profile` | `agent_profile` |
| `X-Session-Id` | `session_id` |
| `X-Task-Id` | `task_id` |
| `X-Parent-Task-Id` | `parent_task_id` |
| `X-Repository` | `repository` |
| `X-Git-Worktree` | `worktree` |
| `X-Commit` | `commit` |
| `X-Request-Id` | reused as record `id` when supplied |

Recorded fields: id, type, time, provider, requested/used model, model id,
model version, reasoning config (small scalar settings from the request:
`reasoning_effort`, `reasoning`, `thinking`, `temperature`, `top_p`,
`max_tokens`), approval status, benchmark run id, agent/session/task ids,
repository/worktree/commit, model switches (`from → to` + reason +
approval status), outcome, HTTP status, duration, token usage when available,
sanitized error, client User-Agent, and metadata (`upstream_attempts`,
`blocked_models`, up to 8 blocked examples).

Model switches are recorded whenever the fallback chain moves to another
provider/model, with the previous failure reason (HTTP status, cooldown,
empty completion, policy block, ...).

## Development action records

`POST /api/v1/provenance/actions` (Bearer token) records code changes, test
runs, reviews and decisions. Required: `agent_id` (header or body). For
`type: "code_change"`: `provider`, `model_id`, `repository`, and either
`commit` or `files`. The endpoint fills the approval status and benchmark id
from the approval store when known, rejects/annotates unapproved models with a
warning, and returns the record id.

Example:

```bash
curl -s -X POST "$ROUTER/api/v1/provenance/actions" \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"type":"code_change","agent_id":"coding-1","provider":"mock",
       "model_id":"model-x","repository":"org/repo","commit":"abc123",
       "files":["pkg/x.go"],"tool_calls":["edit"],"test_results":["go test: pass"],
       "reviewer_results":["reviewer model: pass"]}'
```

## Redaction and limits

`sanitize` removes `Bearer <token>`, `sk-*`, `gsk_*`, `AIza*`, GitHub tokens,
Slack tokens, and `api_key/token/password/secret=...` patterns, collapses
newlines, truncates fields and caps list lengths before writing. The admin
API (`GET /api/v1/provenance?limit=&agent_id=&provider=&model=`) and the UI
show the newest records; `GET /api/v1/agents` aggregates active agents,
sessions, tasks, repositories and models from recent provenance.
