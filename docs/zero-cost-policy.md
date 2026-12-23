# Zero-cost and approval policy

The router is **fail-closed**. A request is only routed when the provider, the
model binding and the request's quota state all pass the hard policy gates.
There is no automatic paid fallback and no ranking-based bypass.

## Hard switches (`proxy:` in config.yaml)

| Key | Default | Meaning |
|---|---|---|
| `zero_cost` | `true` | Only providers with verified zero-cost billing are allowed. Credit/paid/unknown providers and paid features are rejected. |
| `require_model_approval` | `true` | Only a `QUALIFIED` approval binding for the exact provider + model + version + inference config is routable. |
| `commercial_use` | `true` | Treat usage as commercial; providers whose terms do not explicitly allow commercial use are blocked. |
| `require_no_training` | `true` | Block providers whose inputs may be used for model training (or whose policy is unknown). |
| `approval_path` | state dir `approvals.json` | Persistent approval store. |
| `quota_path` | state dir `quota.json` | Persistent quota ledger. |
| `provenance_path` | state dir `provenance.jsonl` | Provenance log (also needed for the admin API). |
| `benchmarks_dir` | state dir `benchmarks` | Quality benchmark reports shown in the API/UI. |
| `open_actions_path` | state dir `open-actions.json` | Required user actions shown in the API/UI. |

## Provider policy fields (`providers[]`)

| Key | Values | Effect |
|---|---|---|
| `billing_mode` | `free_api`, `free_keyless`, `local`, `credit`, `paid`, `unknown` | Anything other than the first three is `COST_RISK`. |
| `tier_type` | `free`, `credit` | `credit` is `COST_RISK`. |
| `zero_cost_verified` | bool | Must be `true`; otherwise `COST_RISK` ("not verified against official documentation"). |
| `requires_payment_method`, `auto_topup` | bool | Either being true is `COST_RISK`. |
| `tos_automated_use` | `allowed`, `restricted`, `unknown` | Only `allowed` passes; otherwise `TOS_RESTRICTED`. |
| `tos_commercial_use` | `allowed`, `restricted`, `unknown` | Checked when `proxy.commercial_use` is true. |
| `trains_on_inputs` | `yes`, `no`, `unknown` | Only `no` passes when `proxy.require_no_training` is true. |
| `free_limits` | `requests_per_day`, `tokens_per_day`, `reset_utc_hour`, `reset_interval`, `max_output_tokens`, `quota_scope` | Enforced by the persistent quota ledger (`quota.json`). |
| `validation_source`, `validation_date` | strings | Documentation trail for the values above. |

Unknown/missing values are treated as unsafe, never as "free".

## Evaluation order (per request)

1. Provider enabled and credentials present (`PROVIDER_UNAVAILABLE` otherwise).
2. Billing/zero-cost checks (`COST_RISK`).
3. Terms and privacy checks (`TOS_RESTRICTED`).
4. Dynamic router models (`auto`, `openrouter/free`, `kilo-auto/free`, `*/auto`, `*/free`) are rejected in strict mode because the model that actually answers is not verifiable.
5. Approval binding: exact `provider_id`, `model_id`, `base_url`, `model_version`, catalog fingerprint and inference config hash must match a `QUALIFIED` record; mismatches become `REVALIDATION_REQUIRED` (`UNTESTED` if no record exists).
6. Quota reservation (`QUOTA_EXHAUSTED`, auto-resumes at the provider reset time).
7. Only then is the provider called. `X-Used-Provider`, `X-Used-Model`, `X-Approval-Status` and `X-Request-Id` are returned.

If every free candidate is blocked, the proxy answers **503 `no_approved_models`**
with `Retry-After`, `X-Proxy-Blocked: true` and the dominant `X-Blocked-Status`.
A explicitly requested blocked model answers **403 `model_not_approved`**; it
is never silently replaced by another model.

## Strict mode removes hidden routing

When `zero_cost` or `require_model_approval` is enabled:

- OpenRouter's `models[]` array fallback is disabled (it could pick an unapproved model).
- The `openrouter/free` ultimate fallback is disabled.
- Models such as `kilo-auto/free` and `orcarouter/free` are blocked even if an approval record exists.

## Dynamic quota management

The quota ledger tracks requests and tokens per bucket (provider or model
scope, daily/weekly/monthly reset at the configured UTC hour). Before an
upstream call the proxy reserves the estimated prompt plus output budget
(`max_tokens`, else `free_limits.max_output_tokens`, else 1024). A response's
`usage` settles the reservation; unknown stream usage keeps the conservative
estimate. Exhaustion marks the approval `QUOTA_EXHAUSTED` with `ResumeStatus=QUALIFIED`
and `QuotaResetAt`; after the reset time the model resumes automatically
without manual intervention. Rate-limit headers, Retry-After, cooldowns and
the existing reliability circuit breaker continue to work as before.

OpenRouter and Kilo Gateway require an explicit `:free` ID and a catalog price check from the last 24 hours. If price verification expires or the catalog changes, the route is blocked. Strict chat requests use router-controlled inference settings, omit provider routing extensions and reject provider-executed tools.

Set `catalog.scan_interval` for periodic metadata scans without inference.
A successful gateway scan with no eligible model entries removes its previous
routes. A failed scan leaves its previous entries subject to the 24-hour
verification limit.
