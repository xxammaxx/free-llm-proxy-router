#!/usr/bin/env python3
"""Run an anonymous Kilo transport probe or a bounded benchmark on loopback."""
import argparse
import datetime
import decimal
import json
import os
import pathlib
import secrets
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

BASE = "https://ai-gateway.kilo.ai/api/v1"
LIMIT = 8 * 1024 * 1024


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


HTTP = urllib.request.build_opener(NoRedirect)


def free_route(model):
    if not model.endswith(":free") or model.startswith("~") or "/" not in model:
        raise ValueError("use a fixed :free model ID")
    with HTTP.open(BASE + "/models", timeout=15) as response:
        catalog = json.loads(response.read(LIMIT + 1))
    row = next((entry for entry in catalog["data"] if entry["id"] == model), None)
    if row is None:
        raise ValueError("model is absent from the current Kilo catalog")
    price = row.get("pricing") or {}
    if not {"prompt", "completion"} <= price.keys() or any(decimal.Decimal(v) != 0 for v in price.values()):
        raise ValueError("current catalog does not establish zero price")
    now = datetime.datetime.now(datetime.timezone.utc).isoformat()
    metadata = {"pricing": price, "supported_parameters": row.get("supported_parameters", [])}
    if row.get("canonical_slug"):
        metadata["revision"] = row["canonical_slug"]
    return {
        "provider_id": "kilo-gateway", "model_id": model, "is_free": True, "tier_type": "free",
        "context_window": row.get("context_length") or 0, "last_verified_at": now, "metadata": metadata,
    }


def correct_function(call):
    try:
        return call["name"] == "record_result" and json.loads(call["arguments"]) == {"value": 42}
    except (KeyError, TypeError, json.JSONDecodeError):
        return False


def collect(response, streaming, api):
    if not streaming:
        data = json.loads(response.read(LIMIT + 1))
        choices = data.get("choices") or []
        choice = choices[0] if choices else {}
        message = choice.get("message") or {}
        tools = [call.get("function", {}) for call in message.get("tool_calls", [])]
        return bool(message.get("content")), tools, choice.get("finish_reason")
    text = False
    tools = {}
    finish = None
    size = 0
    for line in response:
        size += len(line)
        if size > LIMIT:
            raise ValueError("stream exceeds probe size limit")
        if not line.startswith(b"data:"):
            continue
        payload = line[5:].strip()
        if payload == b"[DONE]":
            break
        chunk = json.loads(payload)
        if "error" in chunk or chunk.get("type") == "error":
            return text, list(tools.values()), "stream_error"
        if api == "responses":
            if chunk.get("type") == "response.output_text.delta":
                text |= bool(chunk.get("delta"))
            if chunk.get("type") == "response.output_item.done":
                item = chunk["item"]
                if item.get("type") == "function_call":
                    tools[chunk["output_index"]] = item
            if chunk.get("type") == "response.completed":
                finish = "tool_calls" if tools else "stop"
            continue
        for choice in chunk.get("choices") or []:
            delta = choice.get("delta") or {}
            text |= bool(delta.get("content"))
            for call in delta.get("tool_calls") or []:
                state = tools.setdefault(call.get("index", 0), {"name": "", "arguments": ""})
                fn = call.get("function", {})
                state["name"] += fn.get("name") or ""
                state["arguments"] += fn.get("arguments") or ""
            finish = choice.get("finish_reason") or finish
    return text, list(tools.values()), finish


def benchmark(binary, url, token, model, config, root):
    report_path = root / "benchmark.json"
    runs = 3
    task_ids = "code_reverse_words,bugfix_binary_search,hidden_regression_clamp"
    bench_env = {"HOME": str(root), "XDG_CONFIG_HOME": str(root), "PATH": os.environ["PATH"],
                 "BENCH_API_KEY": token, "GOTOOLCHAIN": "local"}
    result = subprocess.run(
        [binary, "quality", "--config", config, "--endpoint", url + "/v1", "--model", model,
         "--provider", "kilo-gateway", "--runs", str(runs), "--tasks", task_ids,
         "--retries", "0", "--timeout", "40s", "--output", report_path],
        env=bench_env, cwd=root, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=600,
    )
    if not report_path.is_file():
        raise RuntimeError(f"isolated benchmark produced no report (exit {result.returncode})")
    report = json.loads(report_path.read_text())
    return {
        "runs_per_task": runs, "tasks_hash": report["tasks_hash"], "benchmark_run_id": report["id"],
        "inference_profile": "gateway defaults", "failed_requests": report.get("errors", 0),
        "categories": report["categories"], "reference_verdict": report["verdict"]["status"],
    }



def run(binary, entry, mode, api, bench_binary, verify_quota):
    model = entry["model_id"]
    result = {
        "observed_at": entry["last_verified_at"], "provider": "kilo-gateway", "model": model,
        "catalog_revision": entry["metadata"].get("revision"), "mode": mode, "api": api,
        "quality_status": "UNTESTED", "probe_version": 1,
    }
    with tempfile.TemporaryDirectory(prefix="flr-free-probe-") as directory:
        root = pathlib.Path(directory)
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        url = f"http://127.0.0.1:{port}"
        token = secrets.token_hex(24)
        catalog_path = root / "catalog.json"
        catalog_path.write_text(json.dumps({"version": 1, "entries": [entry]}))
        cfg = {
            "proxy": {
                "host": "127.0.0.1", "port": port, "auth_token": token,
                "zero_cost": True, "require_model_approval": False,
                "commercial_use": False, "require_no_training": False,
                "error_log": str(root / "errors.jsonl"),
                "quota_path": str(root / "quota.json"), "provenance_path": str(root / "trace.jsonl"),
            },
            "catalog": {"path": str(catalog_path)},
            "fallback": {"max_attempts": 1, "request_timeout": "35s"},
            "providers": [{
                "id": "kilo-gateway", "base_url": BASE, "enabled": True,
                "billing_mode": "free_keyless", "tier_type": "free", "zero_cost_verified": True,
                "tos_automated_use": "allowed", "timeout": "30s",
                "free_limits": {"requests_per_day": 9 if mode == "benchmark" else 1,
                                "max_output_tokens": 1024 if mode == "benchmark" else 256},
            }],
        }
        cfg_path = root / "config.json"
        cfg_path.write_text(json.dumps(cfg))
        # Supply only the isolated configuration and synthetic prompts. The
        # subprocess gets no ambient API keys or existing router state.
        env = {"HOME": directory, "XDG_CONFIG_HOME": directory, "PATH": "/usr/bin:/bin"}
        with subprocess.Popen([binary, "--config", cfg_path], env=env, cwd=root,
                              stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) as router:
            try:
                for _ in range(60):
                    if router.poll() is not None:
                        raise RuntimeError("isolated router failed to start")
                    try:
                        with HTTP.open(url + "/health", timeout=1):
                            pass
                        break
                    except OSError:
                        time.sleep(.1)
                else:
                    raise RuntimeError("isolated router health check timed out")
                if mode == "benchmark":
                    result.update(benchmark(bench_binary, url, token, model, cfg_path, root))
                    return result
                streaming = mode != "chat"
                payload = {
                    "model": model, "stream": streaming, "max_tokens": 256,
                    "messages": [{"role": "user", "content": "Reply with OK."}],
                }
                if mode == "tools":
                    payload["messages"][0]["content"] = "Call record_result with the integer 42."
                    payload["tools"] = [{"type": "function", "function": {
                        "name": "record_result", "description": "Record an integer in a synthetic test",
                        "parameters": {"type": "object", "properties": {"value": {"type": "integer"}},
                                       "required": ["value"]},
                    }}]
                path = "/v1/chat/completions"
                if api == "responses":
                    path = "/v1/responses"
                    payload["input"] = payload.pop("messages")[0]["content"]
                    payload["max_output_tokens"] = payload.pop("max_tokens")
                    payload["store"] = False
                    if "tools" in payload:
                        payload["tools"] = [{"type": "function", **tool["function"]} for tool in payload["tools"]]
                request = urllib.request.Request(
                    url + path, data=json.dumps(payload).encode(),
                    headers={"Content-Type": "application/json", "Authorization": "Bearer " + token},
                )
                try:
                    with HTTP.open(request, timeout=40) as response:
                        text, tools, finish = collect(response, streaming, api)
                        result.update(http_status=response.status, reported_model=response.headers.get("X-Used-Model"),
                                      approval_status=response.headers.get("X-Approval-Status"),
                                      text_observed=text, tool_calls=len(tools),
                                      expected_function=any(correct_function(call) for call in tools), finish_reason=finish)
                except urllib.error.HTTPError as error:
                    result.update(http_status=error.code, retry_after=error.headers.get("Retry-After"))
                if verify_quota and result["http_status"] == 200:
                    try:
                        with HTTP.open(request, timeout=5) as response:
                            result["quota_check"] = {"http": response.status, "blocked_locally": False}
                    except urllib.error.HTTPError as error:
                        error.read(LIMIT)
                        trace_lines = (root / "trace.jsonl").read_text().splitlines()
                        trace = json.loads(trace_lines[-1])
                        blocked = trace.get("metadata", {}).get("blocked_examples", [])
                        result["quota_check"] = {"http": error.code, "blocked_locally":
                                                 any("QUOTA_EXHAUSTED" in reason for reason in blocked)}
                error_log = root / "errors.jsonl"
                if error_log.exists():
                    events = [json.loads(line) for line in error_log.read_text().splitlines()]
                    if events:
                        result["upstream_status"] = events[-1].get("status")
            finally:
                router.terminate()
                router.wait(timeout=45)
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--proxy", type=pathlib.Path, required=True)
    parser.add_argument("--model", required=True)
    parser.add_argument("--mode", choices=["chat", "stream", "tools", "benchmark"], default="tools")
    parser.add_argument("--api", choices=["chat", "responses"], default="chat")
    parser.add_argument("--bench", type=pathlib.Path, help="path to free-llm-bench for --mode benchmark")
    parser.add_argument("--verify-quota", action="store_true", help="check the second request is blocked by the local one-call quota")
    args = parser.parse_args()
    if args.verify_quota and args.mode == "benchmark":
        parser.error("--verify-quota is only available for transport probes")
    if args.api == "responses" and args.mode not in {"stream", "tools"}:
        parser.error("use --mode stream or --mode tools for the Responses probe")
    if args.mode == "benchmark" and args.bench is None:
        parser.error("--mode benchmark requires --bench")
    bench_binary = args.bench.resolve() if args.bench else None
    result = run(args.proxy.resolve(), free_route(args.model), args.mode, args.api, bench_binary, args.verify_quota)
    print(json.dumps(result, indent=2))
    if args.verify_quota and not result.get("quota_check", {}).get("blocked_locally"):
        return 1
    if args.mode == "benchmark":
        return 0 if result["failed_requests"] == 0 else 1
    if args.mode == "tools":
        return 0 if result.get("expected_function") and result.get("finish_reason") == "tool_calls" else 1
    return 0 if result.get("text_observed") and result.get("finish_reason") == "stop" else 1


if __name__ == "__main__":
    raise SystemExit(main())
