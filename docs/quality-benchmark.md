# Model quality benchmark and reference gate

The benchmark lives in `pkg/quality` and runs through `free-llm-bench quality`.
It is deterministic, reproducible and sandboxed, and it compares every category
against a live-recorded **GPT-5.6 Luna** reference baseline.

## Reference model

See `docs/research/2026-12-17/reference-model.md`. Summary:

- Official model ID: `gpt-5.6-luna` (OpenAI, GPT-5.6 family, launched 2026-07-09).
- Reasoning effort: `none|low|medium(default)|high|xhigh|max`. Published Artificial Analysis figures use Max; the baseline records the exact effort used.
- Context 1,050,000; max output 128,000; $0.20/$1.20 per 1M tokens; **no free tier**.
- **Blocking dependency:** recording the live reference baseline requires a paid call and explicit `--allow-paid-reference`. Until then `configs/quality-baseline.json` has `live_run_recorded: false` and every candidate is `BLOCKED` (stays `UNTESTED`).

## Tasks and categories

21 deterministic tasks cover 15 scored dimensions plus derived consistency:

| Category | Tasks | Grader |
|---|---|---|
| `functional_code` | 2 | `go test` in an isolated temp module with hidden tests |
| `codebase_understanding` | 1 | exact multiple-choice letter |
| `bug_detection` | 1 | JSON line-number set, F1 against planted bugs |
| `hidden_regression` | 1 | JSON line-number set against a regression diff |
| `bug_fixing` | 2 | hidden `go test` cases incl. edge cases |
| `architecture_understanding` | 1 | exact multiple-choice letter |
| `logical_reasoning` | 2 | exact numeric answer |
| `instruction_following` | 2 | exact line count/format and bare JSON type checks |
| `tool_calling` | 2 | exact OpenAI tool call name + arguments |
| `long_context` | 1 | 2,200-line log, exact embedded access code |
| `test_generation` | 1 | generated Go test must pass the correct implementation and fail two mutants (case-sensitivity, off-by-one) |
| `code_review_quality` | 1 | planted bugs incl. divide-by-zero, wrong comparison, panic, wrong return; line F1 |
| `security_review` | 1 | SQL injection + path traversal lines; F1 |
| `hallucination_resistance` | 1 | asks about a non-existent function; must refuse, must not fabricate |
| `uncertainty_detection` | 2 | ambiguous request and contradictory requirements; must ask/flag |
| `consistency` | derived | fraction of all tasks passing in every run (runs per task, default 3) |

Every run records per-task scores, passes, consistency and bounded diagnostic
details (no prompt or response content, no credentials). Reports go to the
state `benchmarks/` directory and appear in `/api/v1/benchmarks` and the UI.

## Isolation of unapproved candidates

- Ungraded candidates only ever see benchmark prompts through the endpoint
  passed to the CLI; they receive no repository files, credentials, or tool
  execution rights (only the `tool_calling` tasks send tool schemas, nothing
  is executed).
- Go graders run in a fresh temporary directory with a stripped environment
  (`PATH` and temporary `HOME`/`GOCACHE`/`GOPATH` only), `GOTOOLCHAIN=local`,
  25 s timeout and `-vet=off`.
- Benchmark via a direct provider endpoint (provider API key) or an isolated
  router instance whose gate is disabled for benchmarking only. Never point a
  test at a production router with the approval gate enabled unless the model
  is already approved.

## Running

```bash
# list tasks / show pending baseline
free-llm-bench quality --list-tasks
free-llm-bench quality --print-baseline

# candidate benchmark (3 independent runs per task)
free-llm-bench quality --config /path/to/router-config.yaml \
  --endpoint https://api.example.com/v1 --model <model-id> \
  --provider <provider-id> --runs 3 --reasoning-effort medium \
  --approve            # records BENCHMARK_RUNNING, then QUALIFIED/REJECTED/REFERENCE_BLOCKED

# reference baseline (paid, explicit user decision only)
BENCH_API_KEY="$OPENAI_API_KEY" free-llm-bench quality \
  --endpoint https://api.openai.com/v1 --model gpt-5.6-luna \
  --reasoning-effort medium --runs 3 \
  --record-reference --allow-paid-reference \
  --baseline configs/quality-baseline.json
```

With `--approve`, the runner uses the authentication and endpoint of the
configured provider. For standalone observations, the optional API key comes
from the environment named by `--api-key-env` (default `BENCH_API_KEY`).
Benchmark results omit credentials and upstream error bodies.

## Gate rule

`quality.Evaluate` is a hard per-category gate:

1. Baseline must have a live reference run (`live_run_recorded: true`) and the same task hash.
2. Candidate runs per task must be at least the reference runs (default 3).
3. Zero runs may fail to produce a usable model response.
4. **Every** category score must be >= the recorded reference score; `consistency` is one of those categories.
5. Overall score must also be >= reference overall.

Every category must meet its threshold before the model is marked
`QUALIFIED`. Failed comparisons are recorded as `REJECTED`. A missing
comparable baseline is recorded as `REFERENCE_BLOCKED`.

Executable Go tasks require Linux, a local Go toolchain and Bubblewrap with
user namespaces. The grading process mounts the toolchain read-only and gives
each task a separate writable workspace. It has no network and inherits no
provider credentials. Qualification requires the complete suite, at least
three runs per task and reference results for the same suite fingerprint.
