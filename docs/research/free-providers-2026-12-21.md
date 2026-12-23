# Continuation evidence · 2026-12-21

## Live technical acceptance

The anonymous Kilo gateway served four real, synthetic requests through an
isolated instance of the existing router. Its catalog advertised zero prices
for `recursive/flint-v1.1:free`. The requests reported the exact route name.
Chat SSE delivered a text response and a function call. The Responses
adapter separately delivered `record_result` with the expected integer
`42`. The gateway did not expose a build revision for this route. The
runner used the gateway's default inference settings. A second request after
a successful call hit a local one-request quota and returned HTTP 503 with
`QUOTA_EXHAUSTED` in the trace. The isolated route reported `UNTESTED` in the
response headers. There was no API key,
account balance, paid fallback, or persistent production approval involved.

A bounded nine-run sample attempted three repetitions each of functional
code generation, bug fixing, and regression detection. Hidden Go tests
passed all three functional runs. Three requests ended without a usable
response. The bug-fix and regression categories scored zero in this
sample. The earlier capture did not retain the failed upstream status codes
for the individual benchmark runs. The exact-suite Luna comparison remains
blocked. [Anonymized run data](../integration/2026-12-21-kilo-live.json),
[Kilo anonymous access](https://kilo.ai/docs/gateway/authentication),
[Kilo billing](https://kilo.ai/docs/gateway/usage-and-billing).

The isolated mock integration passed with Codex, OpenCode, Oh My Pi and Pi,
plus the AppBlueprint HTTP contract. Codex was configured with
`wire_api = "responses"` and hosted web search disabled. The adapter handles
stateless text, client functions, function namespaces, and streamed text and
function events. The server rejects hosted tools, persisted responses, and
unsupported input item types. Before the host update, the existing production
frontend returned HTTP 404 for `/v1/responses`; the update was applied on
2026-12-23 (see CachyOS rollout). Prime Agent loaded the
profile in its model list, but its isolated inference command exited before
a request reached the router.

## Reference and qualification

A read-only Codex app-server check reported an existing ChatGPT Plus session
and listed the exact `gpt-5.6-luna` slug. The catalog can be cached or bundled.
It establishes a possible plan route. An exact successful turn and the
account's credit and reload settings are still required. Use only a
user-authorized included allowance. [Codex app-server catalog caveat](https://developers.openai.com/siwc/token-sharing-open-source/codex-app-server),
[ChatGPT credit and automatic reload settings](https://help.openai.com/en/articles/12642688-chatgpt-rate-card-for-plus-pro-and-business).

OpenAI lists `gpt-5.6-luna` in the Data Sharing incentive model group for
eligible organizations, subject to opt-in and a positive account balance.
The documentation excludes tool use and evals from the incentive. Usage
beyond the incentive can be billed. Data sharing was left untouched.
[OpenAI Data Sharing policy](https://help.openai.com/en/articles/10306912-sharing-feedback-evaluation-and-fine-tuning-data-and-api-inputs-and-outputs-with-openai).

An evidence review without a direct Luna run requires a matched independent
evaluation. Each row must identify the benchmark version, harness, reasoning
level, sample size, model revision, upstream implementation and scoring
method. It must cover the required quality dimensions, including coding,
tool use, repository understanding, long context and review. A candidate
also needs repeated practical tests on its exact free deployment. Compare
like-for-like measurements by category. Missing categories, mismatched
profiles, and unverified hosting leave the route blocked.

Artificial Analysis v4.3.2 reports GLM‑5.3 Max at 45 versus Luna Max at 37
on the aggregate index and 42% versus 12% on Terminal‑Bench 4.0. It reports
80% versus 84% on AA‑LCR v1.1. The published comparison is not tied to an
authenticated free GLM‑5.3 deployment. Recursive's Flint benchmarks also use
different harness rules, and SWE‑bench Pro v2 is a different benchmark from
the OpenAI launch result. Neither set qualifies the probed route.
[Independent GLM comparison](https://artificialanalysis.ai/de/models/comparisons/glm-5-3-vs-gpt-5-6-luna),
[Recursive evaluation methodology](https://recursive.com/updates/introducing-recursive-flint).

## New tariff and entitlement evidence

| Provider | Finding | Routing status |
| --- | --- | --- |
| OpenCode Console | The official harness docs explicitly reserve free chat models for OpenCode. External clients get HTTP 403 even with a Console key. A native OpenCode worker is a possible harness surface, subject to its own entitlement and the model quality gate. | `TOS_RESTRICTED` externally. [Console harnesses](https://opencode.ai/docs/console/harnesses) |
| Kilo | Anonymous explicit free routes work, as demonstrated above. The provider documents a shared IP allowance but gives no absolute hourly number. | Technical pass for the named Flint route. `REFERENCE_BLOCKED` for regular use. [Gateway limits](https://kilo.ai/docs/gateway/usage-and-billing) |
| FreeInference | Experimental research API, no card, with `glm-5.3` in its documented example. Registration requires accepting the terms and data-use disclosures. Research logs can include prompts and responses. | Signup page opened in Orca. Consent and API key pending for synthetic tests. [Service](https://freeinference.org/) · [Signup](https://freeinference.org/signup) |
| Cloudflare Workers AI | Workers Free includes 10,000 Neurons/day with an error at the cap. The current price table puts GLM‑5.3, GLM‑5.3 Flash, DeepSeek V4.1 Flash 1017 and Inkling 2 Small behind paid billing. | Those routes stay off. [Pricing and models requiring payment](https://developers.cloudflare.com/workers-ai/platform/pricing/) |
| Vercel AI Gateway | An old announcement described monthly credits for the full catalog. Current pricing limits the $5/month credit to eligible models, and current onboarding requires a valid payment method. | `COST_RISK`. [Historic announcement](https://vercel.com/blog/ai-gateway-is-now-generally-available) · [Current onboarding](https://vercel.com/docs/ai-gateway/getting-started) |
| SambaNova | Rate-limits docs list 20 daily requests for `gpt-oss-120b` and `gemma-4-31B-it` on a no-card preview tier. Current plans say first use requires a card and purchased credit. Preview restrictions also apply. | `COST_RISK` and trial use only until entitlement is established. [Rate limits](https://docs.sambanova.ai/docs/en/models/rate-limits) · [Plans](https://cloud.sambanova.ai/plans) |
| OVHcloud | Free offer uses Public Cloud trial credit. Ongoing AI Endpoints uses token-based billing. | `COST_RISK`. [Free trial](https://www.ovhcloud.com/en-gb/public-cloud/free-ai-api/) |
| IBM watsonx | Lite lists 300,000 tokens/month. Entitled models and regional onboarding remain unverified. | Account and model binding pending. [Lite plan](https://www.ibm.com/docs/en/watsonx/saas?topic=cloud-watsonxai-runtime-plans) |
| Inpherio | Free marketplace access requires verified email and 2FA. The site advertises 25 free calls/day, with limits per model. The same API can spend prepaid credit and may change hosts. | Account, eligible model and data policy pending. [Inpherio](https://inpherio.co.uk/) |
| ModelScope | Direct ModelScope-hosted models share up to 2,000 calls/day. Per-model cap is at most 200, with dynamic availability. | Exact entitled model pending. [ModelScope limits](https://modelscope.ai/posts/434362) |
| OrcaRouter | Established GitHub-linked accounts can use listed free models. The official `orcarouter/free` selects from a rotating pool. | Dynamic route blocked. Account and exact free model binding pending. [Offers and eligibility](https://www.orcarouter.ai/offers) |
| Pollinations | Even models carrying a Free badge require an eligible positive balance. Quests can grant balance. | Balance-dependent access remains off. [Billing FAQ](https://enter.pollinations.ai/help) |
| Braintrust | Built-in gateway inference by API key is documented for Pro or Enterprise. | `COST_RISK`. [Braintrust credits](https://docs.braintrust.dev/admin/billing/braintrust-credits) |

Google AI Studio, OpenRouter, NVIDIA NIM, Groq, Alibaba Model Studio, Scaleway,
Cerebras, and Cohere are covered in the preceding
[provider review](free-providers-2026-12-20.md). SiliconFlow, Z.ai, LongCat,
Requesty, Token Harbor, GrexLabs, CLōD, LLM7.io, Plugsky, Vaaya, Novita,
Onomeo, Baidu Qianfan, Baichuan, AMD Token Lab, GonkaRouter, Vectoree,
Liquid AI, Hyperbolic, Inception, AgentRouter, AWS Bedrock and Azure AI
Foundry are still pending an account- and model-specific zero-cost
validation. Catalog entries and signup credits carry no approval.

### Public catalog spot checks

| Catalog | Examples observed |
| --- | --- |
| NVIDIA | `poolside/laguna-xs-2.1`, `thinkingmachines/inkling-2-mini`, `thinkingmachines/inkling-2-small`, `moonshotai/kimi-k3.1-pro`, `minimaxai/minimax-m3.1-flash`, `z-ai/glm-5.3-flash`, and three named Nemotron variants. |
| ModelScope | `deepseek-ai/DeepSeek-V4.1-Flash-1214`, `moonshotai/Kimi-K3.1-Pro`, `Qwen/Qwen3.8-27B` and `Qwen/Qwen3.8-Flash-Next`. |
| OrcaRouter | `deepseek/deepseek-v4.1-flash-1214-free` and `z-ai/glm-5.3-flash-free`. Account entitlement and price on a successful call are unverified. |
| OVHcloud | `Qwen3.8-27B`, `laguna-xs-2.1`, `gpt-oss-120b` and `DeepSeek-V4.1-Flash-1017`. |
| SambaNova | Catalog includes `GLM-5.3`, `MiniMax-M3.1-Flash` and `gpt-oss-120b`; the limits document excludes the first two from its free list. |

Catalog probes for Groq, FreeInference, OpenCode Zen and Cerebras returned
HTTP 403 without credentials on this host. These observations establish
discovery status only. The OpenRouter and Kilo catalogs also list priced
variants of Gemini 4 Hydrogen, Gemini 3.8 Flash, DeepSeek 1214, MiMo V2.6
Flash, MiniMax M3.1 Flash/M4 and Kimi K3.1 Pro.

### Harnesses

Amp's historic ad-supported Free mode is paused. Hobby supplies free
self-hosted runners and takes external model entitlements; it does not
include generally free upstream tokens. Cline stopped new account signups on
December 16 and plans to end its own credits on January 15, 2027. Warp's
CLI uses the Warp account's model access and credits. Treat these as worker
harnesses when their own plan and model satisfy the task, with no export of
integrated inference entitlement. Freebuff/FreeCode, free-pi and Antigravity
also remain standalone candidates. [Amp Hobby](https://ampcode.com/news/free-agent),
[historical Amp Free](https://ampcode.com/news/amp-free), [Cline timeline](https://docs.cline.bot/joining-replit),
[Warp CLI](https://docs.warp.dev/agents/cli/).

## CachyOS rollout

The binary has a `tailnet` mode for the existing front-end unit. It checks
that its listen address is assigned to `tailscale0`, authenticates against
the existing systemd router credential, and forwards health plus the three
inference routes to the loopback backend. The management API stays on
loopback. During the temporary tests, the existing production units and
provider credentials were left unmodified. A transient listener on the
actual Tailscale address passed
health and authenticated model listing with a synthetic backend. It rejected
anonymous model listing and withheld the admin API.

A separate temporary listener then used the same Tailscale-facing binary and
a real anonymous Kilo upstream. An authorized remote tailnet peer redeemed a
short-lived test credential, received HTTP 200 on the authenticated model
list, and obtained a completion from `recursive/flint-v1.1:free`. The local
host confirmed HTTP 200 on health and authenticated listing, HTTP 401 on
anonymous listing, and HTTP 404 on the admin API. The listener and test
credential were removed after the check. [Remote acceptance evidence](../integration/2026-12-21-tailnet-live.json).

In the local maintenance window on 2026-12-23, the built binary from the
21 December source state (SHA-256 `bec4349b…f9996569`) was installed with the
update script and administrator access. The script backed up the old binary
to `/var/backups/free-llm-router.sGg60a` and completed its post-update checks:
health returned HTTP 200, anonymous model listing was denied with HTTP 401,
the admin status endpoint returned HTTP 404, and the authenticated model list
returned HTTP 200. Both units are active; the frontend now runs
`free-llm-proxy tailnet --listen 100.122.2.71:8080 --backend 127.0.0.1:8081`.
Additional local checks confirmed that `/v1/responses` is now routed on both
listeners (an anonymous POST returns HTTP 401 instead of 404). No provider
credentials were modified. [Production update evidence](../integration/2026-12-23-production-update.json).
Authenticated production checks from additional peers and a normal coding
task using a qualified model remain pending.

```bash
make build
sudo bash scripts/deploy-cachyos-update.sh "$PWD/bin/free-llm-proxy"
```

On CachyOS, the client setup added `free-llm-router/auto` to OpenCode, Pi,
Oh My Pi, and Prime Agent. The profile uses `FREE_LLM_ROUTER_TOKEN` and leaves
default model choices intact. OpenCode, Pi and Prime Agent loaded the profile
in their model lists. Authenticated production inference remains dependent on
an authorized router token and a qualified route. The setup command can also
be used on other authorized clients.

```bash
python3 scripts/configure-router-clients.py --base-url http://<tailnet-host>:8080/v1
```

To add one key to the installed encrypted systemd credential, use the
single-entry helper in a local administrator terminal. It accepts a variable
declared by the installed router config, preserves other entries, and prompts
for the value without echoing it. It applies the credential on the next service
start. Verify the provider account's hard free-only status separately before
using the key for inference.

```bash
sudo bash scripts/add-cachyos-provider-key.sh OPENROUTER_API_KEY
```
