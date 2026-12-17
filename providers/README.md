# Provider manifests (2026-12-17)

One JSON manifest per candidate in the reconstructed 106-candidate study:
`providers/<id>.json`. Each manifest records the source, catalog free-tier
metadata, a non-authenticated endpoint probe result (`/models`), deep-checked
notes with official docs where available, and the router admission state.

**No candidate is admitted for routing.** Every model is `UNTESTED` and blocked
by the zero-cost + approval gate until provider policy is verified, credentials
exist, the GPT-5.6 Luna reference baseline is recorded and the model passes the
benchmark.

See `docs/research/2026-12-17/provider-validation.md` for the summary and
methodology (original lost report; reconstructed from the Free-LLM catalog
snapshot + task-prompt candidates + local harness inventory).
