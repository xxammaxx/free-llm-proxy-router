# Persistent model approval

## States

| State | Use allowed? | Meaning |
|---|---|---|
| `UNTESTED` | no | No approval record for this binding. |
| `REFERENCE_BLOCKED` | no | A comparable GPT-5.6 Luna reference result is unavailable. |
| `BENCHMARK_RUNNING` | no | Quality benchmark is running; regular use blocked. |
| `REJECTED` | no | Minimum requirements (reference comparison) not met. |
| `QUALIFIED` | **yes** | Every critical benchmark category reaches the recorded GPT-5.6 Luna reference baseline. |
| `REVALIDATION_REQUIRED` | no | Model version, base URL, catalog fingerprint or inference config changed since approval. |
| `QUOTA_EXHAUSTED` | no | Free quota spent; resumes as the stored `resume_status` (requires a recorded resume state) at `quota_reset_at`. |
| `PROVIDER_UNAVAILABLE` | no | Provider disabled, unreachable or missing credentials. |
| `TOS_RESTRICTED` | no | Automated/commercial use or privacy requirement not permitted by terms. |
| `COST_RISK` | no | Zero-cost billing not verifiable (credit/paid/unknown, payment method, auto top-up). |

## Binding

An approval is bound to all of:

- `provider_id` and `model_id`
- `base_url` (normalized)
- catalog fingerprint (`sha256` of provider/model id, free tier, context window, metadata such as tools/vision/pricing fields)
- `model_version` when the provider publishes one (`version`, `model_version`, `snapshot`, `revision`)
- inference config fingerprint (`service_tier`, native fallback settings, free router model)
- optional `inference_overrides` applied to every upstream request (e.g. `reasoning_effort` tested in the benchmark)

Any change to the catalog entry or provider config makes the existing approval
`REVALIDATION_REQUIRED` automatically at request time. Approvals are never
transferred to a model family.

## Files and tools

- Store: `$XDG_CONFIG_HOME/free-llm-proxy-router/approvals.json` (default), mode 0600, atomic writes, append-only history (last 2000 events).
- `GET/POST /api/v1/approvals`, `GET /api/v1/approvals/history` (auth token required). A `QUALIFIED` record posted via the API must carry a complete binding plus `benchmark_run_id`, `evidence` and `reference_model`.
- `free-llm-bench quality --approve` records `BENCHMARK_RUNNING` before the run and writes `QUALIFIED`/`REJECTED`/`UNTESTED` afterwards based on the gate verdict.
- The admin UI shows records, reasons, history and effective per-model status.

## Revalidation and quota

`Store.ResolveAt` computes the effective state at request time. `QUOTA_EXHAUSTED`
records with an elapsed `quota_reset_at` resolve to `resume_status`. The API
and UI show the resolved state. A corrupt or unreadable approval file prevents
startup/reload rather than silently disabling the gate.

Existing stores with the legacy `PASSED` and `FAILED` labels are migrated when loaded. A quota record without a valid resume state requires revalidation.
