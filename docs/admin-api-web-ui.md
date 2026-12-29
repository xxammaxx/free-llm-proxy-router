# Admin API and web interface

All management routes sit behind the same Bearer auth token as the inference
routes (`Authorization: Bearer <proxy.auth_token>`). API keys and tokens are
never returned: provider views expose only `api_key_env` (the variable name),
`has_key` (bool) and `key_count`.

## Web UI

Open `http://<router>:8080/ui` and enter the proxy token (stored in
`sessionStorage` only for the tab). The HTML shell contains no data and is
served without a token (GET/HEAD `/ui` only); every API call it makes sends
the entered token as a `Bearer` header. The page is a single embedded HTML
file with vanilla JS, no external resources, and shows:

Overview (policy, counts, approval status distribution, open actions),
Providers (policy fields, credential presence), Models (approval status and
reason, context window, version), Approvals (records + status history),
Benchmarks (JSON reports), Quotas (remaining/used/limits/reset times),
Agents (active agents, sessions, repos, models), Provenance (requests, model
switches), Errors (error log), Open actions.

## JSON endpoints

| Method | Path | Purpose |
|---|---|---|
| GET | `/api/v1/status` | Policy flags, provider/model counts, approval status histogram, benchmark count, open actions |
| GET | `/api/v1/providers` | Registered providers with zero-cost policy fields, credential presence (never keys), policy verdict, catalog model count |
| GET | `/api/v1/models` | Free catalog models with `approval_status`, `approval_reason`, fingerprint, version, benchmark id; filters `provider_id`, `status`, `approved=true`, `limit` |
| GET | `/api/v1/approvals` | Approval records |
| POST | `/api/v1/approvals` | Create/replace an approval record (a `PASSED` record requires complete binding + `benchmark_run_id`, `evidence`, `reference_model`) |
| GET | `/api/v1/approvals/history?limit=` | Append-only status history |
| GET | `/api/v1/quotas` | Remaining/used requests and tokens, reset times, exhausted flags, raw ledger |
| GET | `/api/v1/benchmarks` | Benchmark result JSON files from `benchmarks_dir` |
| GET | `/api/v1/provenance?limit=&agent_id=&provider=&model=` | Newest-first provenance records |
| POST | `/api/v1/provenance/actions` | Record code changes, test runs, reviews and decisions |
| GET | `/api/v1/errors?limit=` | Newest-first failed upstream calls (from `proxy.error_log`) |
| GET | `/api/v1/agents` | Derived active-agent view (last 15 min = active) from provenance |
| GET | `/api/v1/open-actions` | Required user actions list |
| GET | `/ui` | Web interface |

`/v1/models` also includes `approval_status` and `zero_cost` on each free
model entry so OpenAI-compatible clients and UIs can show what is routable.
