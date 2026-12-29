# Fix 2026-12-29: /ui HTML shell reachable in the browser

## Problem

`docs/admin-api-web-ui.md` documents: "Open `http://<router>:8080/ui` and enter
the proxy token". In the 0.2.0 build `authMiddleware` rejected `GET /ui`
without an `Authorization` header with `401`, so a browser link could never
load the shell and the token prompt never appeared.

## Change

- `pkg/proxy/middleware.go`: `authMiddleware` allows `GET`/`HEAD` on `/ui`
  and `/ui/` without a token. The HTML shell contains no data; it asks for
  the proxy token in the browser and sends it as a `Bearer` header on every
  `/api/v1/*` call. All API routes, `/health`, `/v1/*` and non-GET requests
  stay behind the token.
- Test: `TestAuthMiddleware_AllowsUIShellWithoutToken` in
  `pkg/proxy/errors_test.go`.
- `docs/admin-api-web-ui.md`: note about the public HTML shell.

## Deployment (LXC 101 free-llm-router, 192.168.1.20)

| Field | Value |
|---|---|
| Binary | `/usr/lib/free-llm-proxy-router/free-llm-proxy` |
| SHA-256 (new) | `a63fd680ce83c15d8682f7b7700b50d03414b005963a5daa0af6e8d3a8509820` |
| Backup (0.2.0) | `/var/backups/free-llm-proxy-0.2.0-20261229` |
| Services | `free-llm-proxy`, `free-llm-proxy-private` restarted, both active |

Post-deploy checks:

- `GET /ui` (8080 and 8090) without token: **200** (HTML shell)
- `GET /api/v1/status`, `/health`, `/v1/models` without token: **401**
- same endpoints with Bearer token: **200**

## GitHub

- PR `xxammaxx/free-llm-proxy-router#11` — CI `build-and-test` pass.
