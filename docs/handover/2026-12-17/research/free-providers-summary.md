# Free LLM provider research — 2026-12-06

Full structured report: `research/free-providers.json` (15 providers, 66 models, 77 sources).

## Genuinely free recurring (no card)
- **Google AI Studio / Gemini free tier** — `gemini-4-hydrogen`, `gemini-3.8-flash`, `gemini-3.6-flash`, `gemini-3.5-flash-lite`, `gemini-3.1-flash-lite`, `gemini-3-flash-preview`. 1M context, 65K output (Hydrogen up to 1M with long decode). Free-tier prompts are used to improve Google products; exact free RPM/RPD are not published.
- **Groq** — `openai/gpt-oss-120b`, `openai/gpt-oss-20b`, `qwen/qwen3.8-27b`. 30 RPM, 1,000 RPD, 8K TPM, 200K TPD. 131K context; 65K/16K output.
- **OpenRouter** — 14 zero-price text models including `nvidia/nemotron-3-ultra-550b-a55b:free`, `particle-ai/particle-1:free`, `baidu/ernie-5.5-flash-preview:free`, `google/gemma-4-31b-it:free`. 20 RPM, 50 RPD (1,000 with >= $10 credits). Free endpoints may train on or publish prompts.
- **Cloudflare Workers AI** — 10,000 Neurons/day, 300 RPM text generation, no training. Free-eligible: `@cf/google/gemma-4-26b-a4b-it`, `@cf/openai/gpt-oss-120b`, `@cf/qwen/qwen3.8-27b`, `@cf/zai-org/glm-4.7-flash`, `@cf/nvidia/nemotron-3-120b-a12b`, others.
- **SambaNova** — free tier exists (no payment method): `gpt-oss-120b`, `gemma-4-31B-it`, 128K context, 20 RPM / 20 RPD / 200K TPD. No training by default.
- **OVH AI Endpoints** — keyless anonymous, documented 2 RPM per IP/model. Verified Qwen3.8-27B and gemma-4-26b-a4b. Headers suggest a tighter per-model anonymous cap; use for testing only.
- **ModelScope** — 250 Magicubes/day (~125–500 calls) after Alibaba Cloud real-name verification. `Qwen/Qwen3.8-27B`, `Qwen/Qwen3.8-Flash-Next`, `deepseek-ai/DeepSeek-V4.1-Flash`, `zai-org/GLM-5.2`, `moonshotai/Kimi-K3.1-Pro`, `MiniMax/MiniMax-M3`, `Qwen/Qwen4-35B-A3B`; 262K–1M context, strong coding. May train on non-personal content.
- **Z.ai** — `glm-4.7-flash` free, 200K context, 128K output, tools/reasoning, strong coding. API content not trained unless opt-in. Free rate limits unpublished.
- **NVIDIA NIM** — free prototyping, 40 RPM, no per-token billing. `deepseek-ai/deepseek-v4-flash-0731` (1M ctx), `nvidia/nemotron-3-ultra-550b-a55b` (1M), `nvidia/nemotron-3.5-lightning-30b-a3b`, `nvidia/nemotron-3.5-super-vl-120b-a12b`. Trial only; NVIDIA may use prompts to improve products.
- **Cohere** — trial keys, 1,000 calls/month, 20 RPM. `command-a-03-2025` (256K/8K), `command-a-reasoning-08-2025` (256K/32K). Trial data may be used for improvement; not for production.
- **Pollinations Classic** — keyless `openai-fast`, 4K context, 1.5K output, 1 request/45s, 100/day. Smoke tests only.

## Not viable for zero-cost
- **Cerebras** — no permanent free tier; $5 one-time trial credit, requires verified payment method, expires 30 days.
- **Hetzner** — free experiment ends 2026-12-08; no new experiment keys; paid since 2026-12-01.
- **Mistral** — Free plan has no API usage; API requests fail 402 until paid.
- **GitHub Models** — fully retired 2026-07-30.

## Best for large project generation
1. Gemini 4 Hydrogen (1M ctx, 65K output, strong coding; privacy caveat).
2. ModelScope Qwen3.8-27B / DeepSeek V4.1 Flash / GLM-5.2 / Qwen4-35B-A3B (262K–1M ctx, top coding; real-name + training caveat).
3. Z.ai GLM-4.7-Flash (200K ctx, 128K output; no real-name, no API training).
4. NVIDIA DeepSeek V4 Flash / Nemotron 3 Ultra (1M ctx, 40 RPM; trial/privacy caveat).
5. Groq GPT-OSS 120B / Qwen3.8-27B (1K RPD, fast; 8K TPM limits prompt size).

## Protocol
Most providers expose OpenAI-compatible `chat/completions`. Cohere uses its native v2 Chat API. All listed free chat models output text; OpenRouter also lists two zero-price Lyria audio-output models, which were excluded from chat recommendations.
