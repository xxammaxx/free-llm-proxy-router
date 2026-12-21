#!/usr/bin/env python3
# End-to-end integration test: real coding harnesses -> free-llm-proxy -> mock upstream.
#
# Runs against isolated temporary state (approvals, quota, provenance, catalog)
# and a local mock OpenAI-compatible upstream. It verifies:
#   * the zero-cost/approval gate blocks unapproved models (403/503);
#   * an approved mock model is served with verifiable headers;
#   * provenance records carry agent/session/repo identity;
#   * the admin JSON API and web UI work;
#   * real local harness CLIs (Codex CLI, OpenCode) can talk to the router;
#   * an AppBlueprint GatewayProvider-style HTTP contract works (Node fetch).
#
# The mock provider/model is ONLY for transport integration. It is not a real
# approved model and never touches the production deployment.
#
# Usage: python3 scripts/integration-test.py [--out /path/to/report.json]
import argparse
from concurrent.futures import ThreadPoolExecutor
from datetime import date
import hashlib
import http.server
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path

import requests

ROOT = Path(__file__).resolve().parent.parent
PROXY_BIN = ROOT / "bin" / "free-llm-proxy"
TOKEN = "integration-test-proxy-token"
ADMIN_TOKEN = "integration-test-admin-token"
UPSTREAM_REPLY = "MOCK-ROUTER-OK"


def free_port():
    s = socket.socket()
    s.bind(("127.0.0.1", 0))
    p = s.getsockname()[1]
    s.close()
    return p


def fp_catalog(entry):
    payload = {
        "provider_id": entry["provider_id"], "model_id": entry["model_id"],
        "is_free": entry["is_free"], "tier_type": entry["tier_type"],
        "context_window": entry["context_window"], "metadata": entry.get("metadata", {}),
    }
    s = json.dumps(payload, sort_keys=True, separators=(",", ":"), ensure_ascii=False)
    return "sha256:" + hashlib.sha256(s.encode()).hexdigest()


def fp_inference(provider):
    nf = provider.get("native_features", {}) or {}
    payload = {
        "service_tier": nf.get("service_tier", ""),
        "native_fallback_enabled": bool(nf.get("enabled", False)),
        "free_router_model": nf.get("free_router_model", ""),
        "billing_mode": provider.get("billing_mode", ""),
        "privacy": provider.get("trains_on_inputs", ""),
        "data_retention": provider.get("data_retention", ""),
    }
    s = json.dumps(payload, sort_keys=True, separators=(",", ":"), ensure_ascii=False)
    return "sha256:" + hashlib.sha256(s.encode()).hexdigest()


class MockUpstream(http.server.BaseHTTPRequestHandler):
    calls = 0
    stream_calls = 0
    last_body = None

    def log_message(self, *args):
        pass

    def _send_json(self, code, obj):
        data = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        if self.path.rstrip("/").endswith("/models"):
            self._send_json(200, {"object": "list", "data": [{"id": "mock-model", "object": "model", "owned_by": "mock"}]})
        else:
            self._send_json(404, {"error": {"message": "not found"}})

    def do_POST(self):
        MockUpstream.calls += 1
        n = int(self.headers.get("Content-Length", "0"))
        body = json.loads(self.rfile.read(n) or b"{}")
        MockUpstream.last_body = body
        if body.get("stream"):
            MockUpstream.stream_calls += 1
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            chunks = [
                {"id": "mock-1", "object": "chat.completion.chunk", "model": "mock-model",
                 "choices": [{"index": 0, "delta": {"role": "assistant", "content": UPSTREAM_REPLY}, "finish_reason": None}]},
                {"id": "mock-1", "object": "chat.completion.chunk", "model": "mock-model",
                 "choices": [{"index": 0, "delta": {}, "finish_reason": "stop"}],
                 "usage": {"prompt_tokens": 5, "completion_tokens": 2, "total_tokens": 7}},
            ]
            for c in chunks:
                self.wfile.write(("data: " + json.dumps(c) + "\n\n").encode())
                self.wfile.flush()
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()
            return
        self._send_json(200, {
            "id": "mock-1", "object": "chat.completion", "model": "mock-model",
            "choices": [{"index": 0, "message": {"role": "assistant", "content": UPSTREAM_REPLY}, "finish_reason": "stop"}],
            "usage": {"prompt_tokens": 5, "completion_tokens": 2, "total_tokens": 7},
        })


def wait_health(base, token, timeout=15):
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            r = requests.get(base + "/health", headers={"Authorization": "Bearer " + token}, timeout=2)
            if r.status_code == 200:
                return True
        except Exception:
            pass
        time.sleep(0.2)
    return False


def run_cmd(cmd, env=None, cwd=None, timeout=120):
    t0 = time.time()
    try:
        p = subprocess.run(cmd, env=env, cwd=cwd, timeout=timeout, capture_output=True, text=True)
        return {"exit_code": p.returncode, "stdout": p.stdout[-4000:], "stderr": p.stderr[-4000:], "duration_s": round(time.time() - t0, 2)}
    except subprocess.TimeoutExpired as e:
        output = e.stdout.decode(errors="replace") if isinstance(e.stdout, bytes) else (e.stdout or "")
        return {"exit_code": None, "stdout": output[-4000:], "stderr": "timeout after %ss" % timeout, "duration_s": round(time.time() - t0, 2)}
    except Exception as e:
        return {"exit_code": None, "stdout": "", "stderr": repr(e), "duration_s": round(time.time() - t0, 2)}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", default=str(Path(tempfile.gettempdir()) / f"free-llm-router-integration-{date.today().isoformat()}.json"))
    args = ap.parse_args()
    results = {"date": date.today().isoformat(), "proxy_binary": str(PROXY_BIN), "tests": {}, "harnesses": {}, "notes": []}

    if not PROXY_BIN.exists():
        print("missing binary; run make build first", file=sys.stderr)
        return 2

    tmp = Path(tempfile.mkdtemp(prefix="flr-integration-"))
    results["temp_dir"] = str(tmp)
    upstream = http.server.ThreadingHTTPServer(("127.0.0.1", 0), MockUpstream)
    threading.Thread(target=upstream.serve_forever, daemon=True).start()
    upstream_port = upstream.server_address[1]

    proxy_port = free_port()
    base = f"http://127.0.0.1:{proxy_port}"
    entry = {
        "provider_id": "mock", "model_id": "mock-model", "is_free": True, "tier_type": "free",
        "context_window": 8192, "metadata": {"tool_call": True},
        "discovered_at": "2026-12-17T00:00:00Z", "last_verified_at": "2026-12-17T00:00:00Z",
    }
    catalog = {"version": 1, "updated_at": "2026-12-17T00:00:00Z", "entries": [entry]}
    (tmp / "catalog.json").write_text(json.dumps(catalog))
    provider = {
        "id": "mock", "name": "Mock Integration Provider",
        "base_url": f"http://127.0.0.1:{upstream_port}/v1", "enabled": True,
        "billing_mode": "free_api", "zero_cost_verified": True,
        "requires_payment_method": False, "auto_topup": False,
        "tos_automated_use": "allowed", "tos_commercial_use": "allowed", "trains_on_inputs": "no",
        "validation_source": "integration-test mock", "validation_date": "2026-12-17",
        "free_limits": {"requests_per_day": 1000, "quota_scope": "provider", "reset_utc_hour": 0, "reset_interval": "daily"},
        "discovery": {"models_endpoint": "/models", "all_free": True},
    }
    cfg = {
        "proxy": {
            "host": "127.0.0.1", "port": proxy_port, "auth_token": TOKEN, "admin_token": ADMIN_TOKEN, "cache_ttl": 0,
            "log_level": "warn", "strategy": "adaptive",
            "zero_cost": True, "require_model_approval": True,
            "commercial_use": True, "require_no_training": True,
            "approval_path": str(tmp / "approvals.json"),
            "provenance_path": str(tmp / "provenance.jsonl"),
            "benchmarks_dir": str(tmp / "benchmarks"),
            "open_actions_path": str(tmp / "open-actions.json"),
            "quota_path": str(tmp / "quota.json"),
        },
        "fallback": {"max_attempts": 3, "max_models_per_provider": 3},
        "catalog": {"path": str(tmp / "catalog.json"), "enriched_path": str(tmp / "enriched.json")},
        "providers": [provider],
    }
    (tmp / "config.yaml").write_text(yaml_dump(cfg))
    (tmp / "open-actions.json").write_text(json.dumps({"actions": [
        {"id": "test-action", "title": "Integration test action", "status": "open", "required_for": "test"}
    ]}))

    logf = open(tmp / "proxy.log", "w")
    proxy_env = dict(os.environ, XDG_CONFIG_HOME=str(tmp / "proxy-state"),
                     PROXY_AUTH_TOKEN=TOKEN, PROXY_ADMIN_TOKEN=ADMIN_TOKEN)
    proc = subprocess.Popen([str(PROXY_BIN), "-c", str(tmp / "config.yaml")], env=proxy_env,
                            stdout=logf, stderr=subprocess.STDOUT)
    try:
        if not wait_health(base, TOKEN):
            results["tests"]["proxy_start"] = False
            results["proxy_log_tail"] = (tmp / "proxy.log").read_text()[-2000:]
            raise RuntimeError("proxy did not become healthy")
        results["tests"]["proxy_start_health_auth"] = True
        H = {"Authorization": "Bearer " + TOKEN}
        admin = {"Authorization": "Bearer " + ADMIN_TOKEN}
        denied = requests.get(base + "/api/v1/status", headers=H, timeout=10)
        results["tests"]["inference_token_cannot_manage_approvals"] = {"pass": denied.status_code == 401}

        # 1. Gate blocks unapproved model (strategy and direct).
        r = requests.post(base + "/v1/chat/completions", headers=H,
                          json={"model": "auto", "messages": [{"role": "user", "content": "hi"}]}, timeout=10)
        results["tests"]["gate_blocks_unapproved_strategy"] = {
            "pass": r.status_code == 503 and "no_approved_models" in r.text and r.headers.get("X-Proxy-Blocked") == "true",
            "status": r.status_code, "blocked_status": r.headers.get("X-Blocked-Status"), "calls": MockUpstream.calls,
        }
        r = requests.post(base + "/v1/chat/completions", headers=H,
                          json={"model": "mock-model", "messages": [{"role": "user", "content": "hi"}]}, timeout=10)
        results["tests"]["gate_blocks_unapproved_direct"] = {
            "pass": r.status_code == 403 and "model_not_approved" in r.text, "status": r.status_code,
        }
        if MockUpstream.calls != 0:
            results["notes"].append("upstream was called despite gate block")

        # 2. Approve the mock binding through the admin API (as a benchmark would).
        rec = {
            "provider_id": "mock", "model_id": "mock-model",
            "base_url": provider["base_url"], "model_fingerprint": fp_catalog(entry),
            "inference_config": fp_inference(provider), "model_version": "",
            "status": "QUALIFIED", "reason": "integration test approved mock binding",
            "evidence": "bench:integration-test", "benchmark_run_id": "integration-run-1",
            "reference_model": "GPT-5.6 Luna (baseline pending; integration transport test only)",
        }
        r = requests.post(base + "/api/v1/approvals", headers=admin, json=rec, timeout=10)
        results["tests"]["approval_api_accepts_complete_binding"] = {"pass": r.status_code == 201, "status": r.status_code, "body": r.text[:300]}

        # 3. Direct HTTP client through router with provenance headers.
        ph = dict(H)
        ph.update({"X-Agent-Id": "integration-http", "X-Session-Id": "sess-int-1", "X-Task-Id": "task-int-1",
                   "X-Repository": "integration-test/repo", "X-Git-Worktree": "integration-test", "X-Commit": "0000000"})
        r = requests.post(base + "/v1/chat/completions", headers=ph,
                          json={"model": "auto", "messages": [{"role": "user", "content": "say ok"}],
                                "reasoning_effort": "low"}, timeout=15)
        results["tests"]["approved_chat_non_stream"] = {
            "pass": r.status_code == 200 and UPSTREAM_REPLY in r.text and r.headers.get("X-Used-Model") == "mock-model"
                    and r.headers.get("X-Approval-Status") == "QUALIFIED" and bool(r.headers.get("X-Request-Id")),
            "status": r.status_code, "used_model": r.headers.get("X-Used-Model"),
            "used_provider": r.headers.get("X-Used-Provider"), "approval_status": r.headers.get("X-Approval-Status"),
            "request_id": r.headers.get("X-Request-Id"),
        }
        with requests.post(base + "/v1/chat/completions", headers=ph,
                           json={"model": "auto", "stream": True, "messages": [{"role": "user", "content": "say ok"}]},
                           timeout=15, stream=True) as r:
            body = r.text
            results["tests"]["approved_chat_stream"] = {
                "pass": r.status_code == 200 and "data:" in body and UPSTREAM_REPLY in body and r.headers.get("X-Used-Model") == "mock-model",
                "status": r.status_code, "used_model": r.headers.get("X-Used-Model"),
                "approval_status": r.headers.get("X-Approval-Status"),
            }

        def concurrent_call(index):
            headers = dict(H, **{"X-Agent-Id": f"integration-parallel-{index}"})
            reply = requests.post(
                base + "/v1/chat/completions", headers=headers, timeout=15,
                json={"model": "mock-model", "messages": [{"role": "user", "content": "synthetic parallel request"}]},
            )
            return reply.status_code, reply.headers.get("X-Request-Id"), reply.headers.get("X-Approval-Status")

        with ThreadPoolExecutor(max_workers=4) as executor:
            replies = list(executor.map(concurrent_call, range(4)))
        results["tests"]["parallel_approved_chat"] = {
            "pass": all(status == 200 and rid and approval == "QUALIFIED" for status, rid, approval in replies)
                    and len({rid for _, rid, _ in replies}) == 4,
            "requests": len(replies),
        }

        # 4. Admin API / UI.
        ui = requests.get(base + "/ui", headers=H, timeout=10)
        results["tests"]["web_ui"] = {"pass": ui.status_code == 200 and "Free LLM Router" in ui.text, "status": ui.status_code}
        api_prov = requests.get(base + "/api/v1/providers", headers=admin, timeout=10)
        results["tests"]["admin_api_providers_no_secret"] = {
            "pass": api_prov.status_code == 200 and TOKEN not in api_prov.text and ADMIN_TOKEN not in api_prov.text and "mock" in api_prov.text,
            "status": api_prov.status_code,
        }
        stt = requests.get(base + "/api/v1/status", headers=admin, timeout=10).json()
        results["tests"]["admin_api_status"] = {
            "pass": stt.get("models", {}).get("approved") == 1 and stt.get("models", {}).get("free_catalog") == 1,
            "approved": stt.get("models", {}).get("approved"), "free_catalog": stt.get("models", {}).get("free_catalog"),
        }
        prov = requests.get(base + "/api/v1/provenance?limit=20", headers=admin, timeout=10).json()
        recs = prov.get("records", [])
        found_trace = any(x.get("agent_id") == "integration-http" and x.get("approval_status") == "QUALIFIED" and x.get("outcome") == "success" for x in recs)
        results["tests"]["provenance_http_records"] = {"pass": found_trace, "records": len(recs)}
        act = requests.post(base + "/api/v1/provenance/actions", headers=admin, json={
            "type": "code_change", "agent_id": "integration-http", "provider": "mock", "model_id": "mock-model",
            "repository": "integration-test/repo", "worktree": "integration-test", "files": ["README.md"], "commit": "0000000",
            "tool_calls": ["edit"], "test_results": ["go test ./...: pass"], "reviewer_results": ["synthetic reviewer result"],
        }, timeout=10)
        results["tests"]["provenance_action_code_change"] = {"pass": act.status_code == 201, "status": act.status_code, "body": act.text[:200]}

        # 5. Real harness: Codex CLI with the stateless Responses adapter.
        codex_bin = shutil.which("codex")
        if codex_bin:
            codex_home = tmp / "codex-home"
            codex_home.mkdir()
            work = tmp / "codex-work"
            work.mkdir()
            (codex_home / "config.toml").write_text(
                'model = "mock-model"\n'
                'model_provider = "mockrouter"\n'
                'model_reasoning_effort = "low"\n'
                'approval_policy = "never"\n'
                'web_search = "disabled"\n'
                '[model_providers.mockrouter]\n'
                'name = "Mock Router"\n'
                f'base_url = "{base}/v1"\n'
                'env_key = "MOCK_ROUTER_TOKEN"\n'
                'wire_api = "responses"\n'
                '[model_providers.mockrouter.http_headers]\n'
                'X-Agent-Id = "codex-cli"\n'
                'X-Repository = "integration-test/codex"\n'
            )
            env = dict(os.environ)
            env["CODEX_HOME"] = str(codex_home)
            env["MOCK_ROUTER_TOKEN"] = TOKEN
            res = run_cmd([codex_bin, "exec", "--skip-git-repo-check", "--sandbox", "read-only", "-C", str(work),
                           "Reply with the single word OK."], env=env, timeout=120)
            combined = (res["stdout"] or "") + "\n" + (res["stderr"] or "")
            results["harnesses"]["codex-cli"] = {
                "installed": True, "exit_code": res["exit_code"], "duration_s": res["duration_s"],
                "pass": res["exit_code"] == 0 and UPSTREAM_REPLY in combined,
                "detail": combined[-300:],
                "output_tail": combined[-600:],
            }
        else:
            results["harnesses"]["codex-cli"] = {"installed": False, "pass": False, "detail": "codex not found in PATH"}

        # 6. Real harness: OpenCode (custom OpenAI-compatible provider in isolated XDG dirs).
        oc_bin = shutil.which("opencode") or str(Path.home() / ".opencode" / "bin" / "opencode")
        if Path(oc_bin).exists():
            xdg_cfg = tmp / "oc-config"; xdg_data = tmp / "oc-data"; xdg_cache = tmp / "oc-cache"
            (xdg_cfg / "opencode").mkdir(parents=True); xdg_data.mkdir(); xdg_cache.mkdir()
            work = tmp / "oc-work"; work.mkdir()
            oc_cfg = {
                "$schema": "https://opencode.ai/config.json",
                "model": "mockrouter/mock-model",
                "enabled_providers": ["mockrouter"],
                "provider": {
                    "mockrouter": {
                        "name": "Mock Router",
                        "npm": "@ai-sdk/openai-compatible",
                        "options": {
                            "baseURL": f"{base}/v1", "apiKey": "{env:MOCK_ROUTER_TOKEN}",
                            "headers": {"X-Agent-Id": "opencode-cli", "X-Repository": "integration-test/opencode"},
                        },
                        "models": {"mock-model": {
                            "name": "Mock Model", "limit": {"context": 8192, "output": 1024},
                        }},
                    }
                },
            }
            (xdg_cfg / "opencode" / "opencode.json").write_text(json.dumps(oc_cfg))
            xdg_state = tmp / "oc-state"; xdg_state.mkdir()
            env = dict(os.environ)
            env.update({"XDG_CONFIG_HOME": str(xdg_cfg), "XDG_DATA_HOME": str(xdg_data),
                        "XDG_CACHE_HOME": str(xdg_cache), "XDG_STATE_HOME": str(xdg_state)})
            env["MOCK_ROUTER_TOKEN"] = TOKEN
            env["OPENCODE_CONFIG"] = str(xdg_cfg / "opencode" / "opencode.json")
            env.pop("OPENCODE_CONFIG_CONTENT", None)
            # --standalone uses a private server so an existing background opencode
            # service with the user's profile cannot shadow the isolated config.
            res = run_cmd([oc_bin, "run", "--standalone", "--model", "mockrouter/mock-model", "Reply with the single word OK."],
                          env=env, cwd=str(work), timeout=150)
            combined = (res["stdout"] or "") + "\n" + (res["stderr"] or "")
            results["harnesses"]["opencode"] = {
                "installed": True, "exit_code": res["exit_code"], "duration_s": res["duration_s"],
                "pass": res["exit_code"] == 0 and UPSTREAM_REPLY in combined,
                "output_tail": combined[-800:],
            }
        else:
            results["harnesses"]["opencode"] = {"installed": False, "pass": False, "detail": "opencode not found"}

        # 6b. Real harness: Oh My Pi (omp) with a custom OpenAI-compatible provider in an isolated HOME.
        omp_bin = shutil.which("omp")
        if omp_bin:
            omp_home = tmp / "omp-home"
            (omp_home / ".omp" / "agent").mkdir(parents=True)
            omp_models = (
                "providers:\n"
                "  mockrouter:\n"
                f"    baseUrl: \"{base}/v1\"\n"
                "    api: openai-completions\n"
                "    authHeader: true\n"
                "    apiKey: MOCK_ROUTER_TOKEN\n"
                "    models:\n"
                "      - id: mock-model\n"
                "        name: Mock Model\n"
                "        contextWindow: 8192\n"
                "        maxTokens: 2048\n"
            )
            (omp_home / ".omp" / "agent" / "models.yml").write_text(omp_models)
            work = tmp / "omp-work"; work.mkdir()
            env = dict(os.environ)
            env["HOME"] = str(omp_home)
            env["MOCK_ROUTER_TOKEN"] = TOKEN
            res = run_cmd([omp_bin, "--no-session", "--no-extensions", "--no-skills", "--mode", "text",
                           "--model", "mockrouter/mock-model", "-p", "Reply with the single word OK."],
                          env=env, cwd=str(work), timeout=120)
            combined = (res["stdout"] or "") + "\n" + (res["stderr"] or "")
            results["harnesses"]["omaipi-omp"] = {
                "installed": True, "exit_code": res["exit_code"], "duration_s": res["duration_s"],
                "pass": res["exit_code"] == 0 and UPSTREAM_REPLY in combined,
                "detail": combined[-500:] if not (res["exit_code"] == 0 and UPSTREAM_REPLY in combined) else "ok",
            }
        else:
            results["harnesses"]["omaipi-omp"] = {"installed": False, "pass": False, "detail": "omp not found"}

        pi_bin = shutil.which("pi")
        if pi_bin:
            pi_home = tmp / "pi-home"
            config_dir = pi_home / ".pi" / "agent"
            config_dir.mkdir(parents=True)
            (config_dir / "models.json").write_text(json.dumps({
                "providers": {"mockrouter": {
                    "baseUrl": f"{base}/v1", "api": "openai-completions",
                    "apiKey": "$MOCK_ROUTER_TOKEN", "authHeader": True,
                    "headers": {"X-Agent-Id": "pi", "X-Repository": "integration-test/pi"},
                    "models": [{"id": "mock-model", "name": "Mock Model", "contextWindow": 8192, "maxTokens": 1024}],
                }},
            }))
            workspace = tmp / "pi-work"
            workspace.mkdir()
            env = dict(os.environ, HOME=str(pi_home), PI_CODING_AGENT_DIR=str(config_dir),
                       XDG_CONFIG_HOME=str(pi_home / ".config"), MOCK_ROUTER_TOKEN=TOKEN)
            res = run_cmd([pi_bin, "--no-session", "--no-extensions", "--no-skills", "--no-tools",
                           "--model", "mockrouter/mock-model", "--print", "Reply with the single word OK."],
                          env=env, cwd=str(workspace), timeout=40)
            results["harnesses"]["pi"] = {
                "installed": True, "exit_code": res["exit_code"], "duration_s": res["duration_s"],
                "pass": res["exit_code"] == 0 and UPSTREAM_REPLY in res["stdout"],
                "output_tail": (res["stdout"] + "\n" + res["stderr"])[-500:],
            }
        else:
            results["harnesses"]["pi"] = {"installed": False, "pass": False, "detail": "pi not found"}

        prime_bin = shutil.which("prime-agent")
        if prime_bin:
            prime_home = tmp / "prime-home"
            config_dir = prime_home / ".prime" / "agent"
            config_dir.mkdir(parents=True)
            (config_dir / "models.json").write_text(json.dumps({
                "providers": {"mockrouter": {
                    "baseUrl": f"{base}/v1", "api": "openai-completions",
                    "apiKey": "$MOCK_ROUTER_TOKEN", "authHeader": True,
                    "headers": {"X-Agent-Id": "prime-agent", "X-Repository": "integration-test/prime-agent"},
                    "models": [{"id": "mock-model", "name": "Mock Model", "contextWindow": 8192, "maxTokens": 1024}],
                }},
            }))
            workspace = tmp / "prime-work"
            workspace.mkdir()
            env = {"HOME": str(prime_home), "XDG_CONFIG_HOME": str(prime_home / ".config"),
                   "XDG_DATA_HOME": str(prime_home / ".data"), "PATH": os.environ["PATH"], "MOCK_ROUTER_TOKEN": TOKEN}
            res = run_cmd([prime_bin, "--offline", "--no-session", "--no-skills", "--no-context-files",
                           "--provider", "mockrouter", "--model", "mock-model", "--print", "Reply with the single word OK."],
                          env=env, cwd=str(workspace), timeout=45)
            results["harnesses"]["prime-agent"] = {
                "installed": True, "exit_code": res["exit_code"], "duration_s": res["duration_s"],
                "pass": res["exit_code"] == 0 and UPSTREAM_REPLY in res["stdout"],
                "output_head": (res["stdout"] + "\n" + res["stderr"])[:500],
                "output_tail": (res["stdout"] + "\n" + res["stderr"])[-500:],
            }
        else:
            results["harnesses"]["prime-agent"] = {"installed": False, "pass": False, "detail": "prime-agent not found"}

        # 7. AppBlueprint GatewayProvider contract (Node fetch, same requests it makes).
        node = shutil.which("node")
        if node:
            js = (
                'const base = process.argv[2], token = process.argv[3];\n'
                '(async () => {\n'
                '  const h = { Authorization: "Bearer " + token, "Content-Type": "application/json", "X-Agent-Id": "appblueprint-contract", "X-Repository": "integration-test/appblueprint" };\n'
                '  const models = await fetch(base + "/v1/models", { headers: h });\n'
                '  const mj = await models.json();\n'
                '  const okModels = models.ok && Array.isArray(mj.data) && mj.data.some(m => m.id === "mock-model" && m.approval_status === "QUALIFIED");\n'
                '  const chat = await fetch(base + "/v1/chat/completions", { method: "POST", headers: h, body: JSON.stringify({ model: "auto", messages: [{ role: "user", content: "say ok" }] }) });\n'
                '  const cj = await chat.json();\n'
                '  const okChat = chat.ok && cj.choices && cj.choices[0] && cj.choices[0].message && String(cj.choices[0].message.content).includes("MOCK-ROUTER-OK");\n'
                '  console.log(JSON.stringify({ okModels, okChat, usedModel: chat.headers.get("x-used-model"), approval: chat.headers.get("x-approval-status") }));\n'
                '})().catch(e => { console.error(String(e)); process.exit(1); });\n'
            )
            (tmp / "bp_contract.mjs").write_text(js)
            res = run_cmd([node, str(tmp / "bp_contract.mjs"), base, TOKEN], timeout=30)
            parsed = None
            try:
                parsed = json.loads((res["stdout"] or "").strip().splitlines()[-1])
            except Exception:
                pass
            results["harnesses"]["appblueprint-contract"] = {
                "installed": True, "pass": res["exit_code"] == 0 and bool(parsed and parsed.get("okModels") and parsed.get("okChat")),
                "detail": parsed or res,
            }
        else:
            results["harnesses"]["appblueprint-contract"] = {"installed": False, "pass": False, "detail": "node not found"}

        # 8. Harnesses that need separate configuration/installation: record honest status.
        results["harnesses"]["orca"] = {"installed": bool(shutil.which("orca")), "pass": False,
            "detail": "orca CLI installed; worker model configuration is outside the router HTTP contract and needs a dedicated Orca worker profile"}
        reviewer_skill = Path.home() / ".agents" / "skills" / "universal-agent-reviewer" / "SKILL.md"
        results["harnesses"]["universal-agent-reviewer-skill"] = {"installed": reviewer_skill.is_file(), "pass": False,
            "detail": "No independent model-qualified review was performed"}
        results["harnesses"]["appblueprint-full"] = {"installed": None, "pass": False,
            "detail": "Full AppBlueprint build and execution remain open; the HTTP contract was tested above"}

        # 9. Provenance summary from all harness calls.
        prov2 = requests.get(base + "/api/v1/provenance?limit=100", headers=admin, timeout=10).json()
        agents = sorted({r.get("agent_id", "") for r in prov2.get("records", []) if r.get("agent_id")})
        results["tests"]["provenance_all_agents"] = {"pass": "integration-http" in agents, "agents": agents}
        log = (tmp / "proxy.log").read_text()
        results["tests"]["proxy_log_no_token"] = {"pass": TOKEN not in log and ADMIN_TOKEN not in log}
    finally:
        proc.terminate()
        try:
            proc.wait(timeout=5)
        except Exception:
            proc.kill()
        logf.close()
        upstream.shutdown()
        upstream.server_close()

    passed = all(v.get("pass") for k, v in results["tests"].items() if isinstance(v, dict))
    harness_pass = [k for k, v in results["harnesses"].items() if v.get("pass")]
    results["summary"] = {
        "core_tests_passed": passed,
        "harnesses_passed": harness_pass,
        "harnesses_failed_or_pending": [k for k, v in results["harnesses"].items() if not v.get("pass")],
    }
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(results, indent=1))
    print(json.dumps(results["summary"], indent=1))
    for k, v in results["tests"].items():
        ok = v if isinstance(v, bool) else v.get("pass")
        print("  [%s] test %s" % ("PASS" if ok else "FAIL", k))
    for k, v in results["harnesses"].items():
        print("  [%s] harness %s: %s" % ("PASS" if v.get("pass") else "----", k, v.get("detail", v.get("exit_code"))))
    return 0 if passed else 1


def yaml_dump(obj):
    def scalar(v):
        if isinstance(v, bool):
            return "true" if v else "false"
        if v is None:
            return "null"
        if isinstance(v, (int, float)):
            return str(v)
        return json.dumps(str(v))
    def emit(v, indent=0):
        pad = "  " * indent
        out = []
        if isinstance(v, dict):
            for k, val in v.items():
                if isinstance(val, (dict, list)):
                    out.append(pad + k + ":")
                    out.append(emit(val, indent + 1))
                else:
                    out.append(pad + k + ": " + scalar(val))
        elif isinstance(v, list):
            for it in v:
                if isinstance(it, dict):
                    first = True
                    for k, val in it.items():
                        prefix = (pad + "- ") if first else (pad + "  ")
                        first = False
                        if isinstance(val, (dict, list)):
                            out.append(prefix + k + ":")
                            out.append(emit(val, indent + 2))
                        else:
                            out.append(prefix + k + ": " + scalar(val))
                else:
                    out.append(pad + "- " + scalar(it))
        return "\n".join(out)
    return emit(obj) + "\n"


if __name__ == "__main__":
    sys.exit(main())
