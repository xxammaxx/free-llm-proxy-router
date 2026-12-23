# Free provider verification · 2026-12-20

## Reference and qualification

OpenAI documents `gpt-5.6-luna` with six reasoning settings from `none` to
`max`. The API model is billed per token. These are the scores in the OpenAI
launch report. They are external measurements and cannot be loaded as scores
for the router's own suite.

| Benchmark | Published Luna score |
| --- | ---: |
| SWE-Bench Pro | 62.7% |
| DeepSWE 1.1 | 67.2% |
| Terminal-Bench 2.1 | 84.7% |
| Artificial Analysis Coding Agent Index 1.1 | 74.6 |
| Artificial Analysis Intelligence Index 4.1 | 51.2 |
| Agents' Last Exam | 50.3% |

Sources: [OpenAI model card](https://developers.openai.com/api/docs/models/gpt-5.6-luna), [OpenAI launch evaluation](https://openai.com/index/gpt-5-6/), [Artificial Analysis benchmark methodology](https://artificialanalysis.ai/agents/coding-agents).

The repository has no comparable reference results for this suite. There are
zero new model qualifications and zero paid inference calls. The current
Artificial Analysis index uses different benchmarks and versions. Its scores
cannot be compared directly with the published 1.1/4.1 figures. The comparison
between GLM-5.3 Max and GPT-5.6 Luna Max is for those evaluated deployments and
does not identify the upstream and reasoning configuration served by a free
OpenRouter route. [Artificial Analysis comparison](https://artificialanalysis.ai/models/comparisons/glm-5-3-vs-gpt-5-6-luna)

## Priority providers

| Provider | Documented or observed | Open gate |
| --- | --- | --- |
| Gemini API / AI Studio | Google's API price table lists free input and output for Hydrogen and Helium. Grounding and other features have distinct billing rules. The unauthenticated catalog returned 403. | Google's terms restrict making API clients available to EEA users to Paid Services. No project entitlement or payable integration was opened. |
| NVIDIA NIM | Hosted API Trial terms limit use to trials and exclude production. The DeepSeek V4.1 Flash catalog entry marks its free endpoint deprecated. The unauthenticated catalog returned 33 entries, including MiniMax M3.1 Flash, Kimi K3.1 Pro, GLM-5.3 Flash, Nemotron 3 Ultra and several 3.5 variants. | No production entitlement established for the named DeepSeek, Kimi, MiniMax, GLM or Nemotron candidates. |
| OpenRouter | Public catalog HTTP 200. It returned 14 `:free` IDs with zero input and output prices, including GLM-5.3, Nemotron 3 Ultra and two Gemma 4 variants. Two of those 14 IDs start with `~` and are excluded by the routing policy. No free ERNIE-5.5 Flash ID appeared. | No qualified upstream variant. The published low-credit tier is 20 RPM and 50 requests/day. Account limits were not read. |
| Kilo AI Gateway | Public catalog HTTP 200. Official anonymous access is limited to free models under an IP-scoped shared quota. Anonymous synthetic probes produced HTTP 429 for Intellect 4 and HTTP 400 for Nemotron 3 Ultra. A later Intellect 4 tool-call probe also returned HTTP 429. | No successful inference, no confirmed 200 requests/hour, and no resolved upstream privacy or quality evidence. |
| OpenCode Console / Zen | Public `/zen/v1/models` returned HTTP 200 to curl and 403 to a Python client in a repeated check. The official catalog marks inputs and outputs free for several routes, including DeepSeek V4.1 Flash 1214 Free. The documented chat and Responses endpoints differ. The DeepSeek promotion is time-limited, with zero retention and no training stated for that route. | No authorized account-level entitlement verified. Muse Ember uses Responses, which this router build does not expose as an upstream adapter. No route has qualifying results. |

Sources: [Google pricing](https://aistudio.google.com/docs/pricing#gemini-4-hydrogen),
[Google Gemini API terms](https://aistudio.google.com/docs/terms#use-restrictions),
[NVIDIA Trial terms](https://assets.ngc.nvidia.com/products/api-catalog/legal/NVIDIA%20API%20Trial%20Terms%20of%20Service.pdf),
[NVIDIA DeepSeek catalog](https://build.nvidia.com/deepseek-ai/deepseek-v4.1-flash),
[NVIDIA MiniMax model card](https://build.nvidia.com/minimaxai/minimax-m3.1-flash/modelcard),
[OpenRouter catalog](https://openrouter.ai/api/v1/models),
[OpenRouter limits](https://openrouter.ai/docs/api_reference/limits),
[Kilo authentication](https://kilo.ai/docs/gateway/authentication),
[Kilo billing and quotas](https://kilo.ai/docs/gateway/usage-and-billing),
[OpenCode Console models](https://opencode.ai/docs/console/models/).

## Other candidates

- GroqCloud has a documented free plan with quotas by model. Qwen 3.8 27B and
  GPT-OSS 120B are listed. No evidence qualifies either deployment.
  [Groq free plan limits](https://console.groq.com/docs/rate-limits)
- Cloudflare Workers AI has a free allocation. Confirm the account stays on
  Workers Free and select a qualified model before routing live traffic.
  [Workers AI pricing](https://developers.cloudflare.com/workers-ai/platform/pricing/)
- Cerebras documents free trial limits for its Shared Inference catalog.
  Cohere distinguishes trial evaluation keys from metered production keys.
  Neither trial has been approved for general routing.
  [Cerebras limits](https://inference-docs.cerebras.ai/support/rate-limits),
  [Cohere FAQ](https://docs.cohere.com/v1/docs/cohere-faqs)
- Scaleway bills over its included allocation. Alibaba Singapore offers a
  finite onboarding quota with an account setting that stops inference on
  exhaustion. The setting is off by default and was not verified on an
  account. Both remain disabled.
  [Scaleway FAQ](https://www.scaleway.com/en/docs/generative-apis/faq/),
  [Alibaba Free Quota Only](https://www.alibabacloud.com/help/en/model-studio/new-free-quota)
- The Claude for Open Source program requires an eligible maintainer or
  contributor and an application. No program entitlement was established.
  [Anthropic program announcement](https://www.anthropic.com/research/coordinated-vulnerability-disclosure-timelines)
- Z.ai, ModelScope, LongCat, LLM7.io, Pollinations AI, Onomeo, SiliconFlow,
  FreeTheAI, Aion Labs, FreeInference, OVHcloud, Gonka Broker and OrcaRouter
  remain unqualified. The older registry and discovery directories are leads.
  These candidates did not receive a new end-to-end account and tariff
  verification in this change.
  [Previous candidate inventory](2026-12-17/provider-validation.md),
  [Free LLM API Hub](https://github.com/pacocartones/free-llm-api-hub),
  [Provider directory](https://github.com/mnfst/awesome-free-llm-apis)

## Harnesses

Kilo Gateway and OpenCode Console document separate inference APIs. GitHub
documents a Copilot SDK with OAuth and user-specific authentication, but
Copilot Free documents automatic model selection. None of these harnesses
supplied a qualifying exact free binding. Freebuff/FreeCode, free-pi, Cline,
Antigravity CLI and Codex remain standalone alternatives for this deployment.
An externally routable, free and qualified inference entitlement was not
verified for their harness allowances. No session credentials from those
applications were reused.

Sources: [Kilo Gateway](https://kilo.ai/docs/gateway),
[OpenCode Console](https://opencode.ai/docs/console/models/),
[Copilot plans](https://docs.github.com/en/copilot/get-started/plans),
[Copilot SDK authentication](https://docs.github.com/en/enterprise-cloud@latest/copilot/how-tos/copilot-sdk/auth/authenticate),
[Freebuff overview](https://freebuff.com/blog/freecode-introducing-freebuff-free-coding-agent),
[Antigravity pricing](https://antigravity.google/pricing/).

## CachyOS and integration

The existing systemd router and separate tailnet frontend were active and
enabled at inspection. The upstream systemd credentials and service process
environment were inaccessible to the desktop user. The live frontend returned
HTTP 401 to an unauthenticated Models request and HTTP 404 for the management
and health paths. The Models and management checks were also performed from
one other tailnet computer. Three peer devices responded to Tailscale ping.
Ping alone does not establish access to the inference API.

The installed host binary reports a modified build of revision `77e0fcb`.
The source changes require deployment by a host administrator and authenticated
acceptance tests. A reboot, authenticated remote inference, a successful
external coding task and independent review remain open.

An isolated local instance of the new router returned HTTP 200 on liveness,
HTTP 401 for a missing inference token, an empty authorized OpenAI model
list and HTTP 401 when the inference token was used for administration.
Eight concurrent authenticated inference requests received HTTP 503 with
`no_approved_models`. OpenCode v2.3.0 used its custom OpenAI-compatible provider
to send a coding request to this installation. The request hit the same
quality gate and the isolated workspace stayed empty.

An OpenCode provider example using an inference-scoped token:

```json
{
  "provider": {
    "free-llm-router": {
      "npm": "@ai-sdk/openai-compatible",
      "name": "Free LLM Router",
      "options": {
        "baseURL": "{env:FREE_LLM_ROUTER_BASE_URL}",
        "apiKey": "{env:FREE_LLM_ROUTER_TOKEN}"
      },
      "models": {
        "auto": {
          "name": "Free LLM Router Auto",
          "limit": { "context": 8192, "output": 1024 }
        }
      }
    }
  }
}
```

The example keeps existing provider choices intact. The demonstration uses the
`free-llm-router/auto` selector and caps the client context conservatively until
a qualified model's limits are known.
[OpenCode provider configuration](https://opencode.ai/docs/providers/#custom)

The mock transport suite passed with OpenCode, Oh My Pi and Pi. The AppBlueprint
HTTP contract passed through Node. Four simultaneous authenticated completions
through the local mock returned distinct request IDs. Codex CLI requires a
Responses adapter for a custom provider and could not use this chat endpoint.
These results cover transport with a local test fixture. No external model
was qualified by them.
