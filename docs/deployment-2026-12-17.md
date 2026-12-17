# Deployment 2026-12-17: LXC 101 free-llm-router -> 0.2.0

## What was deployed

| Field | Value |
|---|---|
| Host | Proxmox VE `pve` 192.168.1.136, LXC 101 `free-llm-router` (192.168.1.20) |
| Previous package | `free-llm-proxy-router` 0.1.13 |
| New package | `free-llm-proxy-router` **0.2.0** (fork build 2026-12-17, based on upstream 0.1.18 + gate/benchmark/provenance/admin changes) |
| Package file | `free-llm-proxy-router_0.2.0_amd64.deb` (built locally with `dpkg-deb`, static `CGO_ENABLED=0` binaries) |
| Package SHA-256 | `ae2fc3dfce10fc64f429a2cd8c08b8d5b11113b641c37a1982f7fff75d159f47` |
| Deployed binary SHA-256 | `d1ea2a66dbc6e7c49936689c4f11812fd8c69249d22fae15b84aa27d09105a41` (`/usr/lib/free-llm-proxy-router/free-llm-proxy`, verified on container) |
| Services | `free-llm-proxy` (8080), `free-llm-proxy-private` (8090), `free-llm-catalog.timer` unchanged |
| Backups | `/var/backups/free-llm-proxy-0.1.13` (old binary); `/etc/free-llm-proxy-router/config.yaml.bak-0.1.13-20261217` and `config-private.yaml.bak-0.1.13-20261217` |
| Credentials | Not copied or printed. Token stays in `/root/.flr_token` on the container and QtPass. |

## Config changes on the container

Both `/etc/free-llm-proxy-router/config.yaml` and `config-private.yaml` were
patched in place (backups above, permissions preserved):

- `proxy:` now explicitly sets `zero_cost: true`, `require_model_approval: true`,
  `commercial_use: true`, `require_no_training: true`.
- Every known provider block received the research-backed policy fields
  (`billing_mode`, `zero_cost_verified`, `requires_payment_method`,
  `auto_topup`, `tos_automated_use`, `tos_commercial_use`, `trains_on_inputs`,
  `validation_source`, `validation_date`, `free_limits`). Unknown providers stay
  at the unsafe defaults (blocked).

Per-service state directories were initialised with empty
`approvals.json`, `open-actions.json` (6 required user actions),
`benchmarks/`, and writable provenance/quota files:

- `/var/lib/free-llm-proxy-router/.config/free-llm-proxy-router/`
- `/var/lib/free-llm-proxy-router-private/.config/free-llm-proxy-router/`

## Post-deployment verification (2026-12-17)

| Check | Result |
|---|---|
| `systemctl is-active free-llm-proxy free-llm-proxy-private` | active / active |
| `dpkg-query -W free-llm-proxy-router` | 0.2.0 |
| `/health` with token (8080 and 8090) | 200 / 200 |
| `/health` without token | 401 |
| `/ui` with token (localhost and from pve via 192.168.1.20) | 200 |
| `/api/v1/status` | `zero_cost=true`, `require_model_approval=true`, `approved=0`, `free=105`, open-actions=6 |
| Model status histogram (105 deployed catalog models) | PROVIDER_UNAVAILABLE=86, TOS_RESTRICTED=16, COST_RISK=3 |
| `/v1/chat/completions` (`model: auto`) | **503** `no_approved_models` (fail-closed, no upstream call) |
| `/api/v1/provenance` after blocked request | 1 record, outcome `no_approved_models`, blocked_models=105 |
| `/api/v1/providers` | 37 providers, 5 enabled without key, 0 policy-allowed |
| Startup log | `policy: zero_cost=true require_model_approval=true approved_models=0 approval_records=0 provenance=true` + warning that requests pause until approval |

## Expected operational state

**0 approved models is intentional.** The deployment now refuses to use any
unverified provider/model instead of silently routing through old defaults.
Production inference resumes only after the open user actions are resolved:

1. Populate provider API keys in `/etc/free-llm-proxy-router/proxy.env`.
2. Record the paid GPT-5.6 Luna reference baseline (user decision).
3. Review commercial-use/training terms and update provider policy fields.
4. Benchmark candidate bindings and approve them (`free-llm-bench quality --approve`).

All four are listed in `/api/v1/open-actions` and shown in the UI.

## Rollback

```bash
# on pve, inside LXC 101
systemctl stop free-llm-proxy free-llm-proxy-private
cp -a /var/backups/free-llm-proxy-0.1.13 /usr/lib/free-llm-proxy-router/free-llm-proxy
cp -a /etc/free-llm-proxy-router/config.yaml.bak-0.1.13-20261217 /etc/free-llm-proxy-router/config.yaml
cp -a /etc/free-llm-proxy-router/config-private.yaml.bak-0.1.13-20261217 /etc/free-llm-proxy-router/config-private.yaml
systemctl start free-llm-proxy free-llm-proxy-private
```

(dpkg metadata would still say 0.2.0; the restored 0.1.13 binary is the running
one until a package reinstall.)
