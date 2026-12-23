#!/usr/bin/env python3
"""Add a router profile to installed local clients, leaving their defaults intact."""
import argparse
import datetime
import json
import os
from pathlib import Path
import shutil
import stat
import tempfile
from urllib.parse import urlsplit

PROVIDER_ID = "free-llm-router"
NAME = "Free LLM Router"
TOKEN_ENV = "FREE_LLM_ROUTER_TOKEN"


def write_atomic(path, text):
    path.parent.mkdir(parents=True, exist_ok=True)
    mode = stat.S_IMODE(path.stat().st_mode) if path.exists() else 0o600
    with tempfile.NamedTemporaryFile(mode="w", dir=path.parent, delete=False) as handle:
        temporary = Path(handle.name)
        try:
            handle.write(text)
            handle.close()
            temporary.chmod(mode)
            os.replace(temporary, path)
        finally:
            temporary.unlink(missing_ok=True)


def add_json(path, key, value, backups):
    if path.is_symlink():
        raise ValueError(f"{path} is a symlink")
    if path.exists():
        data = json.loads(path.read_text())
    else:
        data = {}
    providers = data.setdefault(key, {})
    if PROVIDER_ID in providers:
        if providers[PROVIDER_ID] != value:
            raise ValueError(f"{path} already configures {PROVIDER_ID}")
        return
    if path.exists():
        backups.mkdir(parents=True, exist_ok=True, mode=0o700)
        shutil.copy2(path, backups / (path.parent.name + "-" + path.name))
    providers[PROVIDER_ID] = value
    write_atomic(path, json.dumps(data, indent=2, ensure_ascii=False) + "\n")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base-url", required=True, help="router API URL ending with /v1")
    args = parser.parse_args()
    base = args.base_url.rstrip("/")
    parts = urlsplit(base)
    if (parts.scheme not in {"http", "https"} or not parts.hostname or parts.path != "/v1"
            or parts.username or parts.password or parts.query or parts.fragment):
        parser.error("--base-url must be an HTTP(S) endpoint ending with /v1")
    home = Path.home()
    cfg = Path(os.environ.get("XDG_CONFIG_HOME", home / ".config"))
    state = Path(os.environ.get("XDG_STATE_HOME", home / ".local" / "state"))
    backups = state / "free-llm-router" / "client-backups" / datetime.datetime.now().strftime("%Y%m%dT%H%M%S")
    model = {"id": "auto", "name": NAME, "contextWindow": 8192, "maxTokens": 1024}

    failures = 0
    for program, path in (("pi", home / ".pi/agent/models.json"),
                          ("prime-agent", home / ".prime/agent/models.json"),
                          ("opencode", cfg / "opencode/opencode.jsonc"),
                          ("omp", home / ".omp/agent/models.yml")):
        if not shutil.which(program):
            continue
        try:
            if program == "opencode":
                native_json = path.with_suffix(".json")
                if native_json.exists() and not path.exists():
                    path = native_json
                add_json(path, "provider", {
                    "name": NAME, "npm": "@ai-sdk/openai-compatible",
                    "options": {"baseURL": base, "apiKey": "{env:" + TOKEN_ENV + "}",
                                "headers": {"X-Agent-Id": program}},
                    "models": {"auto": {"name": NAME, "limit": {"context": 8192, "output": 1024}}},
                }, backups)
            elif program == "omp":
                template = f"""providers:
  {PROVIDER_ID}:
    baseUrl: {json.dumps(base)}
    api: openai-completions
    authHeader: true
    apiKey: {TOKEN_ENV}
    headers:
      X-Agent-Id: omp
    models:
      - id: auto
        name: {NAME}
        contextWindow: 8192
        maxTokens: 1024
"""
                if path.is_symlink() or (path.exists() and path.read_text() != template):
                    raise ValueError(f"{path} already exists and needs an additive YAML edit")
                if not path.exists():
                    write_atomic(path, template)
            else:
                add_json(path, "providers", {
                    "baseUrl": base, "api": "openai-completions", "apiKey": "$" + TOKEN_ENV,
                    "authHeader": True, "headers": {"X-Agent-Id": program}, "models": [model],
                }, backups)
            print(f"{program}: profile {PROVIDER_ID} available at {path}")
        except (OSError, ValueError, TypeError, AttributeError) as error:
            print(f"{program}: {error}")
            failures += 1
    return 1 if failures else 0


if __name__ == "__main__":
    raise SystemExit(main())
