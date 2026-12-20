# Admin API and web interface

Set a distinct `PROXY_ADMIN_TOKEN` to enable the management API and UI.
The inference token only authorizes the `/v1/` routes. Provider views
display credential presence and environment variable names. `GET /health`
is an unauthenticated liveness check.

## Web UI

Open `http://<router>:8080/ui` and enter the admin token (stored in
`sessionStorage` only for the tab). The page is a single embedded HTML file
with vanilla JS, no external resources, and shows:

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
| POST | `/api/v1/approvals` | Create/replace an approval record (a `QUALIFIED` record requires complete binding + `benchmark_run_id`, `evidence`, `reference_model`) |
| GET | `/api/v1/approvals/history?limit=` | Append-only status history |
| GET | `/api/v1/quotas` | Remaining/used requests and tokens, reset times, exhausted flags, raw ledger |
| GET | `/api/v1/benchmarks` | Benchmark result JSON files from `benchmarks_dir` |
| GET | `/api/v1/provenance?limit=&agent_id=&provider=&model=` | Newest-first provenance records |
| POST | `/api/v1/provenance/actions` | Record code changes, test runs, reviews and decisions |
| GET | `/api/v1/errors?limit=` | Newest-first failed upstream calls (from `proxy.error_log`) |
| GET | `/api/v1/agents` | Derived active-agent view (last 15 min = active) from provenance |
| GET | `/api/v1/open-actions` | Required user actions list |
| GET | `/ui` | Web interface |

In strict mode, `/v1/models` lists policy-approved model IDs only. Use
`/api/v1/models` for blocked candidates and their reasons. The request model
`auto` remains available for policy-checked routing.
