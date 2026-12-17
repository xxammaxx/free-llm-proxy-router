# Provider validation – 2026-12-17 (reconstructed 106-candidate study)

## Provenance of this dataset

The original 106-provider deep-research report from 2026-12-17 was not found locally (see `docs/handover/2026-12-17/HANDOVER.md`). This dataset is a transparent reconstruction:

- **92** entries come from the Free-LLM open catalog snapshot (`github.com/nejib1/Free-LLM`, MIT, `data/providers.json`, updated 2026-12-14, generated 2026-12-17, fetched 2026-12-17).
- **14** entries are the task-prompt candidates that are not in that catalog (Freebuff CLI, OpenCode Zen, Mistral AI, Google Antigravity CLI, SambaNova Cloud) plus the local harness/platform inventory (OmaiPi = installed Oh My Pi `omp`, Prime Agent, Orca, OpenCode, Codex CLI, Universal Agent Reviewer Skill, AppBlueprint, Kilo Code, Aider).
- Endpoint probes (`GET <base_url>/models`, one request per provider, 2026-12-17) record only reachability/auth status. A 200 response is **not** proof of free pricing: several endpoints return non-zero pricing fields.
- No candidate is approved for routing. Every model starts as `UNTESTED` and is blocked by the zero-cost + approval gate.

## Counts

- Total candidates: 106 (catalog 92, task/local 14)
- Categories: api_provider=70, gateway=16, local_runtime=9, coding_harness=9, skill=1, platform=1
- Endpoint probe results: reachable_public_models=44, reachable_auth_required=31, skipped=11, not_found=7, http_405=1, probe_error=1, not_applicable_harness=11
- Reachable providers with a public models list without auth (HTTP 200): 44
- Providers with auth-required endpoints (401/403): 31

## Deep-checked key candidates

| Candidate | Category | Probe | Free verified | Trains on inputs | Commercial ToS | Automated ToS | Notes |
|---|---|---|---|---|---|---|---|
| Cloudflare Workers AI (`cloudflare-workers-ai`) | api_provider | None skipped | None | unknown | unknown | allowed | Requires account_id; handover records 10,000 neurons/day free allocation. Config placeholder must be replaced; billing/privacy unclear -> not verified for zero-cost gate. |
| FreeInference (`freeinference`) | api_provider | 200 reachable_public_models | False | yes | restricted | allowed | Harvard SEAS MadSys Lab. Free for research/education, API key via email signup, no card. All prompts/responses logged for research; anonymized data may be open-sourced. /models returns 5 models with non-zero pricing fiel |
| Gonka Broker (`gonka-broker`) | gateway | 200 reachable_public_models | False | unknown | unknown | unknown | /models returns 4 models with non-zero per-token pricing fields (HTTP 200). Catalog lists truly_free -> billing must be confirmed; blocked. |
| Google AI Studio (`google-ai-studio`) | api_provider | 403 reachable_auth_required | True | yes | unknown | allowed | Free tier with per-project limits, no card. Handover records that free-tier content is used to improve Google products -> blocks default no-training policy. |
| Groq (`groq-cloud`) | api_provider | 401 reachable_auth_required | True | no | unknown | allowed | Official free tier per model, no credit card; handover 2026-12-06 records clear no-training privacy posture. ToS for commercial use not legally reviewed yet. /models returns 401 without key (endpoint reachable). |
| Inpherio (`inpherio`) | api_provider | 200 reachable_public_models | None | unknown | unknown | unknown | /models returns 187 models (HTTP 200). Free tier per catalog only; pricing/privacy not validated. |
| Kilo AI Gateway (`kilo-gateway`) | gateway | 200 reachable_public_models | True | unknown | unknown | allowed | Free models via Kilo Gateway (price-0 entries, e.g. kilo-auto/free). Docs warn Auto Free may route to providers that log prompts and use them to improve services (incl. NVIDIA trial endpoints). Dynamic router model kilo- |
| ModelScope (`modelscope`) | api_provider | 200 reachable_public_models | True | unknown | unknown | allowed | /models returns 200 without key. Handover: 500 req/day per model, 2,000/day total; privacy unclear. |
| NVIDIA NIM (`nvidia-nim`) | api_provider | 200 reachable_public_models | False | unknown | unknown | allowed | /models reachable (HTTP 200). Handover records finite free trial credits; Kilo docs state NVIDIA trial endpoints log data for improvement. Billing classified credit -> blocked by zero-cost policy. |
| OpenRouter (`openrouter`) | api_provider | 200 reachable_public_models | True | unknown | unknown | allowed | Free models are those with zero prompt/completion price (:free). Free daily limit is account-level (50 req/day without balance per handover 2026-12-06; paid balance raises it). Strict mode disables openrouter/free and th |
| OrcaRouter (`orcarouter`) | gateway | 200 reachable_public_models | False | unknown | unknown | allowed | /models returns 216 models including mixed paid pricing and dynamic orcarouter/free router. Dynamic router excluded by strict approval gate; billing not verified. |
| OVH AI Endpoints (`ovh-ai`) | api_provider | 200 reachable_public_models | False | unknown | unknown | unknown | /models returns 200 without key. Handover records anonymous access limited to ~1-2 requests then a 25-day IP block; not a reliable recurring free tier -> zero-cost not verified. |
| Sarvam AI (`sarvam-ai`) | api_provider | 200 reachable_public_models | False | unknown | unknown | allowed | /models returns 200 (small model list). Catalog lists trial credits -> blocked by zero-cost policy. |
| Scaleway Generative APIs (`scaleway`) | api_provider | 401 reachable_auth_required | False | unknown | unknown | allowed | /models returns 401 without key (reachable). Catalog lists trial credits -> billing classified credit, blocked by zero-cost policy. |
| SiliconFlow (`siliconflow`) | api_provider | 401 reachable_auth_required | None | unknown | unknown | unknown | CN /models returns 401 without key (reachable). Catalog lists truly_free; config uses .com endpoint; not independently validated. |
| Vercel AI Gateway (`vercel-ai-gateway`) | gateway | 200 reachable_public_models | False | unknown | unknown | allowed | /models returns 451 models (HTTP 200), free and paid mixed. Gateway billing not verified as strictly zero-cost per model -> blocked. |
| Z.AI (GLM) (`z-ai`) | api_provider | 401 reachable_auth_required | True | unknown | unknown | allowed | /models returns 401 without key (endpoint reachable). Handover: Flash models free, ~1,000 req/day; privacy unclear. |
| OpenCode Zen (`opencode-zen`) | gateway | 200 reachable_public_models | None | unknown | unknown | allowed | OpenCode Zen /models returns 132 models (HTTP 200). Docs define free models as opencode/opencode-go models with no input price; account or OPENCODE_API_KEY required. Output pricing and data policy not verified -> zero-co |
| Mistral AI (`mistral-ai`) | api_provider | 401 reachable_auth_required | True | yes | unknown | allowed | Free Experiment plan with workspace limits; handover records training on inputs by default -> blocks no-training policy. Paid API exists. /models 401 without key (reachable). |
| SambaNova Cloud (`sambanova-cloud`) | api_provider | 200 reachable_public_models | False | unknown | unknown | allowed | /models returns 4 models with non-zero pricing fields (HTTP 200). Trial credits per catalog -> blocked by zero-cost policy. |

## Harnesses and platforms

| Candidate | Category | Notes |
|---|---|---|
| Freebuff CLI (`freebuff-cli`) | coding_harness | Free unlimited coding agent (CLI/desktop/web). Not an OpenAI-compatible gateway; harness inventory only. |
| Google Antigravity CLI (`google-antigravity-cli`) | coding_harness | Google Antigravity coding agent platform/CLI with paid and free tiers; it is a harness, not an OpenAI-compatible API for this router. Model quality and terms not evaluated. |
| OmaiPi (Oh My Pi / omp) (`omaipi`) | coding_harness | Assumption: mapped to installed Oh My Pi (omp) harness at ~/.local/bin/omp (the only matching local harness). Integration uses OpenAI-compatible endpoint env/config; real integration test pending. |
| Prime Agent (RLM) (`prime-agent`) | coding_harness | Current harness (Prime Agent / RLM) installed locally. Consumes OpenAI-compatible endpoints through its provider/skills configuration; verify routing through the proxy with an approved model. |
| Orca (`orca`) | coding_harness | Orca CLI installed at ~/.config/orca/linux-orca-cli-shim/orca. Orchestrates worker agents; workers use their own model config. Integration via worker profiles is pending. |
| OpenCode (`opencode`) | coding_harness | OpenCode CLI installed at ~/.opencode/bin/opencode. Supports custom OpenAI-compatible providers in opencode.jsonc; local auth currently contains deepseek only. |
| Codex CLI (`codex-cli`) | coding_harness | Codex CLI installed at ~/.local/bin/codex. Supports custom model_providers with base_url and wire_api="chat" in config.toml. Local config currently uses ChatGPT auth with gpt-6.1-terra. |
| Universal Agent Reviewer Skill (`universal-agent-reviewer-skill`) | skill | Reviewer skill named in the task prompt. No standalone installation found in the local inventory; integration contract is the OpenAI-compatible /v1 endpoint plus provenance headers. |
| AppBlueprint (`appblueprint`) | platform | Consumer project. Its GatewayProvider (src/ai/gateway.ts) uses GET /v1/models and POST /v1/chat/completions with Bearer tokens. Needs an end-to-end test against the deployed router. |
| Kilo Code (`kilo-code`) | coding_harness | Kilo Code IDE extension/CLI uses the Kilo Gateway; free models available. Harness, not a router provider. |
| Aider (`aider`) | coding_harness | Open-source CLI coding agent; consumes OpenAI-compatible endpoints via OPENAI_API_BASE/OPENAI_API_KEY. Not installed locally. |

## All 106 candidates

| # | ID | Name | Category | Free tier (catalog) | Base URL | /models probe | Validation |
|---:|---|---|---|---|---|---|---|
| 1 | `aethercomputee` | AetherComputee | api_provider | truly_free | https://api.aethercomputee.com/v1 | 200 | catalog_and_probe |
| 2 | `agnes-ai` | Agnes AI | api_provider | truly_free | https://apihub.agnes-ai.com/v1 | 401 | catalog_and_probe |
| 3 | `ai-horde` | AI Horde (OpenAI-compatible front) | api_provider | truly_free | https://oai.aihorde.net/v1 | 200 | catalog_and_probe |
| 4 | `aion-labs` | Aion Labs | api_provider | truly_free | https://api.aionlabs.ai/v1 | 200 | catalog_and_probe |
| 5 | `amd-radeon-cloud-china` | AMD Radeon Cloud (Token Factory) | api_provider | truly_free | https://developer.amd.com.cn/radeon/api/v1 | 401 | catalog_and_probe |
| 6 | `amd-token-lab` | AMD Token Lab | api_provider | trial_credits | https://api.tokenlab.amd.com/v1 | 401 | catalog_and_probe |
| 7 | `architect-inference` | Architect Inference | api_provider | trial_credits | https://router.inference.ai.exchange/v1 | 200 | catalog_and_probe |
| 8 | `axforge` | AxForge | api_provider | truly_free | https://api.axforge.ai/v1 | 401 | catalog_and_probe |
| 9 | `baichuan` | Baichuan AI | api_provider | trial_credits | https://api.baichuan-ai.com/v1 | 401 | catalog_and_probe |
| 10 | `baseten` | Baseten | api_provider | trial_credits | https://inference.baseten.co/v1 | 401 | catalog_and_probe |
| 11 | `bf16` | BF16 | api_provider | trial_credits | https://api.bf16.ai/v1 | 200 | catalog_and_probe |
| 12 | `bytez` | Bytez | api_provider | truly_free | https://api.bytez.com/models/v2/openai/v1 | 401 | catalog_and_probe |
| 13 | `cerebras` | Cerebras | api_provider | trial_credits | https://api.cerebras.ai/v1 | 403 | catalog_and_probe |
| 14 | `cerebrium` | Cerebrium | api_provider | trial_credits | https://api.cortex.cerebrium.ai/v4 | 404 | catalog_and_probe |
| 15 | `cheapllm` | CheapLLM | api_provider | truly_free | https://cheapllm.shop/v1 | 200 | catalog_and_probe |
| 16 | `cloudflare-workers-ai` | Cloudflare Workers AI | api_provider | truly_free | https://api.cloudflare.com/client/v4/accounts/{account_id}/ai/run/ | skipped | deep_validated_docs |
| 17 | `cohere` | Cohere | api_provider | truly_free | https://api.cohere.ai/v1 | 401 | catalog_and_probe |
| 18 | `dahl-inference` | Dahl Inference | api_provider | trial_credits | https://inference.dahl.global/v1 | 200 | catalog_and_probe |
| 19 | `fireworks-ai` | Fireworks AI | api_provider | trial_credits | https://api.fireworks.ai/inference/v1 | 401 | catalog_and_probe |
| 20 | `freeinference` | FreeInference | api_provider | truly_free | https://freeinference.org/v1 | 200 | deep_validated_docs_and_probe |
| 21 | `friendli-ai` | Friendli AI | api_provider | trial_credits | https://inference.friendli.ai/v1 | 404 | catalog_and_probe |
| 22 | `google-ai-studio` | Google AI Studio | api_provider | truly_free | https://generativelanguage.googleapis.com/v1beta | 403 | deep_validated_docs_and_probe |
| 23 | `grexlabs` | GrexLabs | api_provider | truly_free | https://www.grexlabs.in/api/v1 | 200 | catalog_and_probe |
| 24 | `groq-cloud` | Groq | api_provider | truly_free | https://api.groq.com/openai/v1 | 401 | deep_validated_docs_and_probe |
| 25 | `hpc-ai` | HPC-AI Model APIs | api_provider | trial_credits | https://api.hpc-ai.com/inference/v1 | 401 | catalog_and_probe |
| 26 | `hyperbolic` | Hyperbolic | api_provider | trial_credits | https://api.hyperbolic.ai/inference/v1 | 401 | catalog_and_probe |
| 27 | `ibm-watsonx` | IBM watsonx.ai (Lite plan) | api_provider | truly_free | https://us-south.ml.cloud.ibm.com/ml/v1/text/chat?version=2025-02-11 | 405 | catalog_only |
| 28 | `iflytek-spark` | iFlytek Spark Lite | api_provider | truly_free | https://spark-api-open.xf-yun.com/v1 | 401 | catalog_and_probe |
| 29 | `inception-labs` | Inception Labs | api_provider | trial_credits | https://api.inceptionlabs.ai/v1 | 200 | catalog_and_probe |
| 30 | `inola` | Inola | api_provider | truly_free | https://api.inola.ai/v1/infer | 404 | catalog_and_probe |
| 31 | `inpherio` | Inpherio | api_provider | truly_free | https://inpherio.co.uk/v1 | 200 | deep_validated_probe |
| 32 | `jina-ai` | Jina AI (Embeddings / Reader API) | api_provider | trial_credits | https://api.jina.ai/v1/embeddings | 404 | catalog_and_probe |
| 33 | `llm-kiwi` | LLM.kiwi | api_provider | truly_free | https://api.llm.kiwi/v1 | 200 | catalog_and_probe |
| 34 | `meganova` | MegaNova AI | api_provider | truly_free | https://api.meganova.ai/v1 | 200 | catalog_and_probe |
| 35 | `mistral-ai` | Mistral AI | api_provider | — | https://api.mistral.ai/v1 | 401 | deep_validated_docs |
| 36 | `mixlayer` | Mixlayer | api_provider | truly_free | https://models.mixlayer.ai/v1 | 401 | catalog_and_probe |
| 37 | `moark` | Moark (Gitee AI) | api_provider | truly_free | https://api.moark.com/v1 | 200 | catalog_and_probe |
| 38 | `modal` | Modal | api_provider | truly_free | — | skipped | catalog_only |
| 39 | `modelscope` | ModelScope | api_provider | truly_free | https://api-inference.modelscope.cn/v1 | 200 | deep_validated_probe |
| 40 | `nlp-cloud` | NLP Cloud | api_provider | truly_free | https://api.nlpcloud.io/v1 | 404 | catalog_and_probe |
| 41 | `nous-portal` | Nous Portal | api_provider | truly_free | https://inference-api.nousresearch.com/v1 | 200 | catalog_and_probe |
| 42 | `novita-ai` | Novita AI | api_provider | trial_credits | https://api.novita.ai/v3/openai | 200 | catalog_and_probe |
| 43 | `nvidia-nim` | NVIDIA NIM | api_provider | truly_free | https://integrate.api.nvidia.com/v1 | 200 | deep_validated_probe |
| 44 | `openrouter` | OpenRouter | api_provider | truly_free | https://openrouter.ai/api/v1 | 200 | deep_validated_docs_and_probe |
| 45 | `opentyphoon` | OpenTyphoon (Typhoon API) | api_provider | truly_free | https://api.opentyphoon.ai/v1 | 200 | catalog_and_probe |
| 46 | `ovh-ai` | OVH AI Endpoints | api_provider | truly_free | https://oai.endpoints.kepler.ai.cloud.ovh.net/v1 | 200 | deep_validated_docs_and_probe |
| 47 | `plugsky` | Plugsky | api_provider | truly_free | https://api.plugsky.com/v1 | 200 | catalog_and_probe |
| 48 | `pollinations-ai` | Pollinations.ai | api_provider | truly_free | https://gen.pollinations.ai/v1 | 200 | catalog_and_probe |
| 49 | `qwen-alibaba` | Qwen (Alibaba) | api_provider | trial_credits | https://dashscope-intl.aliyuncs.com/api/v1 | probe_error | catalog_only |
| 50 | `regolo-ai` | Regolo.ai | api_provider | trial_credits | https://api.regolo.ai/v1 | 200 | catalog_and_probe |
| 51 | `replicate` | Replicate | api_provider | trial_credits | https://api.replicate.com/v1 | 401 | catalog_and_probe |
| 52 | `runcrate` | Runcrate (free inference) | api_provider | truly_free | https://api.runcrate.ai/v1 | 200 | catalog_and_probe |
| 53 | `sail-research` | Sail Research | api_provider | trial_credits | https://api.sailresearch.com/v1 | 401 | catalog_and_probe |
| 54 | `sambanova-cloud` | SambaNova Cloud | api_provider | — | https://api.sambanova.ai/v1 | 200 | deep_validated_probe |
| 55 | `sarvam-ai` | Sarvam AI | api_provider | trial_credits | https://api.sarvam.ai/v1 | 200 | deep_validated_probe |
| 56 | `scaleway` | Scaleway Generative APIs | api_provider | trial_credits | https://api.scaleway.ai/v1 | 401 | deep_validated_probe |
| 57 | `sea-lion` | SEA-LION API | api_provider | truly_free | https://api.sea-lion.ai/v1 | 401 | catalog_and_probe |
| 58 | `sensenova` | SenseNova (SenseTime) | api_provider | truly_free | https://token.sensenova.cn/v1 | 401 | catalog_and_probe |
| 59 | `siliconflow` | SiliconFlow | api_provider | truly_free | https://api.siliconflow.cn/v1 | 401 | deep_validated_probe |
| 60 | `simplellm` | SimpleLLM | api_provider | truly_free | https://api.simplellm.eu/v1 | 401 | catalog_and_probe |
| 61 | `tencent-tokenhub` | Tencent Cloud TokenHub | api_provider | trial_credits | https://tokenhub-intl.tencentcloudmaas.com/v1 | 401 | catalog_and_probe |
| 62 | `uncensoredlabs` | UncensoredLabs | api_provider | trial_credits | https://uncensoredlabs.dev/v1 | 200 | catalog_and_probe |
| 63 | `upstage` | Upstage | api_provider | trial_credits | https://api.upstage.ai/v1/solar | 401 | catalog_and_probe |
| 64 | `vertex-ai-express` | Google Vertex AI express mode (Gemini Enterprise Agent Platform) | api_provider | trial_credits | https://aiplatform.googleapis.com/v1/publishers/google/models/MODEL_ID:generateContent | 404 | catalog_and_probe |
| 65 | `vlm-run` | VLM Run Gateway | api_provider | trial_credits | https://gateway.vlm.run/v1/openai | 200 | catalog_and_probe |
| 66 | `volcengine-ark` | Volcengine Ark (ByteDance Doubao) | api_provider | trial_credits | https://ark.cn-beijing.volces.com/api/v3 | 401 | catalog_and_probe |
| 67 | `voyage-ai` | Voyage AI (embeddings & rerankers) | api_provider | trial_credits | https://api.voyageai.com/v1/embeddings | 404 | catalog_and_probe |
| 68 | `z-ai` | Z.AI (GLM) | api_provider | truly_free | https://api.z.ai/api/paas/v4 | 401 | deep_validated_probe |
| 69 | `zhipu-bigmodel` | Zhipu BigModel (China) | api_provider | truly_free | https://open.bigmodel.cn/api/paas/v4 | 401 | catalog_and_probe |
| 70 | `zro` | Zro (MoonMath) | api_provider | truly_free | https://zro.moonmath.ai/v1 | 401 | catalog_and_probe |
| 71 | `aider` | Aider | coding_harness | — | — | not_applicable_harness | harness_inventory |
| 72 | `codex-cli` | Codex CLI | coding_harness | — | — | not_applicable_harness | harness_inventory |
| 73 | `freebuff-cli` | Freebuff CLI | coding_harness | — | — | not_applicable_harness | harness_inventory |
| 74 | `google-antigravity-cli` | Google Antigravity CLI | coding_harness | — | — | not_applicable_harness | harness_inventory |
| 75 | `kilo-code` | Kilo Code | coding_harness | — | — | not_applicable_harness | harness_inventory |
| 76 | `omaipi` | OmaiPi (Oh My Pi / omp) | coding_harness | — | — | not_applicable_harness | harness_inventory |
| 77 | `opencode` | OpenCode | coding_harness | — | — | not_applicable_harness | harness_inventory |
| 78 | `orca` | Orca | coding_harness | — | — | not_applicable_harness | harness_inventory |
| 79 | `prime-agent` | Prime Agent (RLM) | coding_harness | — | — | not_applicable_harness | harness_inventory |
| 80 | `aihubmix` | AIHubMix (free models) | gateway | truly_free | https://aihubmix.com/v1 | 200 | catalog_and_probe |
| 81 | `bazaarlink` | BazaarLink | gateway | truly_free | https://api.bazaarlink.ai/v1 | 200 | catalog_and_probe |
| 82 | `gonka-broker` | Gonka Broker | gateway | truly_free | https://proxy.gonkabroker.com/v1 | 200 | deep_validated_probe |
| 83 | `hanzo` | Hanzo AI | gateway | truly_free | https://api.hanzo.ai/v1 | 200 | catalog_and_probe |
| 84 | `inferbase` | Inferbase | gateway | truly_free | https://api.inferbase.ai/v1 | 200 | catalog_and_probe |
| 85 | `kado` | Kado | gateway | truly_free | https://api.kado.so/v1 | 200 | catalog_and_probe |
| 86 | `kilo-gateway` | Kilo AI Gateway | gateway | truly_free | https://ai-gateway.kilo.ai/api/v1 | 200 | deep_validated_docs_and_probe |
| 87 | `kiosapi` | Kiosapi.id | gateway | truly_free | https://api.kiosapi.id/v1 | 200 | catalog_and_probe |
| 88 | `llmtr` | LLMTR | gateway | truly_free | https://llmtr.com/v1 | 200 | catalog_and_probe |
| 89 | `opencode-zen` | OpenCode Zen | gateway | — | https://opencode.ai/zen/v1 | 200 | deep_validated_docs_and_probe |
| 90 | `orcarouter` | OrcaRouter | gateway | truly_free | https://api.orcarouter.ai/v1 | 200 | deep_validated_probe |
| 91 | `requesty` | Requesty | gateway | truly_free | https://router.requesty.ai/v1 | 200 | catalog_and_probe |
| 92 | `routeway` | Routeway | gateway | truly_free | https://api.routeway.ai/v1 | 200 | catalog_and_probe |
| 93 | `token-harbor` | Token Harbor | gateway | truly_free | https://tokenharbor.ai/v1 | 401 | catalog_and_probe |
| 94 | `vaaya` | Vaaya | gateway | truly_free | https://vaaya.ai/api/llm/v1 | 200 | catalog_and_probe |
| 95 | `vercel-ai-gateway` | Vercel AI Gateway | gateway | truly_free | https://ai-gateway.vercel.sh/v1 | 200 | deep_validated_docs_and_probe |
| 96 | `bentoml` | BentoML | local_runtime | trial_credits | http://localhost:3000 | skipped | catalog_only |
| 97 | `gpt4all` | GPT4All | local_runtime | truly_free | http://localhost:4891/v1 | skipped | catalog_only |
| 98 | `jan-ai` | Jan.ai | local_runtime | truly_free | http://localhost:1337/v1 | skipped | catalog_only |
| 99 | `koboldcpp` | KoboldCpp | local_runtime | truly_free | http://localhost:5001/api/v1 | skipped | catalog_only |
| 100 | `llama-cpp` | llama.cpp | local_runtime | truly_free | http://localhost:8080/v1 | skipped | catalog_only |
| 101 | `llamafile` | llamafile | local_runtime | truly_free | http://localhost:8080/v1 | skipped | catalog_only |
| 102 | `lm-studio` | LM Studio | local_runtime | truly_free | http://localhost:1234 | skipped | catalog_only |
| 103 | `ollama` | Ollama | local_runtime | truly_free | http://localhost:11434 | skipped | catalog_only |
| 104 | `text-generation-webui` | Text Generation WebUI | local_runtime | truly_free | http://localhost:5000/v1 | skipped | catalog_only |
| 105 | `appblueprint` | AppBlueprint | platform | — | — | not_applicable_harness | harness_inventory |
| 106 | `universal-agent-reviewer-skill` | Universal Agent Reviewer Skill | skill | — | — | not_applicable_harness | harness_inventory |

## Admission outcome

**0 providers and 0 models are admitted for routing.** Blocking reasons:
- `zero_cost`: most providers are credit/trial, unverified free pricing, or mixed free/paid gateways; a 200 `/models` response with non-zero pricing fields is a cost risk.
- `TOS_RESTRICTED` / privacy: free tiers that log prompts or train on inputs (e.g. Google AI Studio free tier, Mistral Experiment, FreeInference) are blocked while `proxy.require_no_training=true`; commercial-use permission has not been legally reviewed for most providers.
- `model_approval`: every model is `UNTESTED`; the GPT-5.6 Luna reference baseline has no live run yet (paid model, no free tier).

## Related files

- `provider-candidates.json` / `.csv` – full structured data
- `providers/<id>.json` – one manifest per candidate
- `reference-model.md` / `.json` – GPT-5.6 Luna identification and sources
- `docs/zero-cost-policy.md` – how the router enforces these fields
