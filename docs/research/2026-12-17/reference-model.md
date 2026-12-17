# Reference model: GPT-5.6 Luna

Checked against official sources on 2026-12-17. Full structured data: `reference-model.json`.

## Identification

| Field | Value |
|---|---|
| Official name | GPT-5.6 Luna |
| Provider | OpenAI |
| Model ID | `gpt-5.6-luna` |
| Snapshot IDs | `gpt-5.6-luna` (no dated snapshot published on the model page) |
| Family | GPT-5.6 (launched 2026-07-09 together with Sol and Terra) |
| Bedrock ID | `openai.gpt-5.6-luna` |

Disambiguation: OpenRouter additionally lists `openai/gpt-5.6-luna-pro` (a variant) and batch endpoints. A newer **GPT-6 Luna** belongs to the GPT-6 family. Neither is the reference model.

## Configuration

- Reasoning effort supported: `none`, `low`, `medium` (API default), `high`, `xhigh`, `max`.
- Context window: 1,050,000 tokens; max output: 128,000 tokens.
- Modalities: text + image input, text output.
- Knowledge cutoff: 2026-02-16.
- Pricing: $0.20 / 1M input, $1.20 / 1M output (paid; prompts over 272K input tokens cost 2x/1.5x).
- **Free tier: not supported** (OpenAI rate-limit table).

Ambiguity to resolve before recording the baseline: "GPT-5.6 Luna" does not specify reasoning effort. The API default is `medium`; Artificial Analysis labels its published figures "GPT-5.6 Luna (Max)". The benchmark baseline records the `reasoning_effort` used for the live reference run, so the comparison is bound to one concrete configuration.

## Why it blocks approval today

The router must not spend money. GPT-5.6 Luna has no free tier, therefore it cannot be called automatically. The reproducible benchmark is implemented (`pkg/quality`, `free-llm-bench quality`), and the pending baseline (`configs/quality-baseline.json`) has `live_run_recorded: false`. While that is false, every candidate model is evaluated as **BLOCKED** (record status stays UNTESTED) even if it finishes the benchmark.

To unblock: with explicit user approval of the paid call, run once:

```bash
# choose medium (API default) or max; the same value must be used for candidates
BENCH_API_KEY="$OPENAI_API_KEY" free-llm-bench quality \
  --endpoint https://api.openai.com/v1 \
  --model gpt-5.6-luna \
  --reasoning-effort medium \
  --runs 3 \
  --record-reference --allow-paid-reference \
  --baseline configs/quality-baseline.json
```

After that, candidates can be benchmarked on the identical tasks and approved only if every category reaches the recorded reference score.

## Sources

- https://developers.openai.com/api/docs/models/gpt-5.6-luna
- https://openai.com/index/gpt-5-6/
- https://openrouter.ai/openai/gpt-5.6-luna
- https://artificialanalysis.ai/models/gpt-5-6-luna
