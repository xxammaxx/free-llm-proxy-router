#!/usr/bin/env python3
"""Derive a privacy-restricted config from the primary config.

Only providers whose policy marks private_repos_ok are enabled in the derived
file. The derived instance listens on its own port and uses its own enriched
cache so both processes can run side by side without sharing writable files.
"""
import json
import re
import sys

SRC = "/etc/free-llm-proxy-router/config.yaml"
DST = "/etc/free-llm-proxy-router/config-private.yaml"
POLICY = "/etc/free-llm-proxy-router/provider-policy.json"

with open(POLICY, "r", encoding="utf-8") as fh:
    policy = json.load(fh)
providers = policy.get("providers", {})
allowed = {pid for pid, p in providers.items()
           if (p.get("privacy") or {}).get("private_repos_ok") is True}
if not allowed:
    sys.exit("no privacy-approved provider in policy")

# Local providers are only useful when their server is actually listening;
# otherwise every private request would wait for a connection timeout.
LOCAL_PORTS = {"lm-studio": 1234, "ollama-local": 11434, "llama-cpp": 8081,
               "jan": 1337, "gpt4all": 4891, "koboldcpp": 5001, "llamafile": 8082,
               "text-generation-webui": 5000}


def listening(port):
    import socket
    s = socket.socket()
    s.settimeout(0.4)
    try:
        s.connect(("127.0.0.1", port))
        return True
    except OSError:
        return False
    finally:
        s.close()


for pid, port in LOCAL_PORTS.items():
    if pid in allowed and not listening(port):
        allowed.discard(pid)

with open(SRC, "r", encoding="utf-8") as fh:
    lines = fh.readlines()

out = []
current = None
for line in lines:
    m = re.match(r"^  - id:\s*(\S+)\s*$", line)
    if m:
        current = m.group(1)
    elif re.match(r"^\S", line) and not line.startswith("#"):
        current = None  # left the providers list
    if current and re.match(r"^    enabled:", line):
        line = "    enabled: %s\n" % ("true" if current in allowed else "false")
    if current is None and re.match(r"^  port:\s*\d+", line):
        line = "  port: 8090\n"
    if current is None and re.match(r"^  enriched_path:", line):
        line = '  enriched_path: "/var/lib/free-llm-proxy-router-private/.free-llm-proxy-router/enriched.json"\n'
    out.append(line)

text = "".join(out)
# Guard: the port rewrite must have happened.
if not re.search(r"(?m)^  port: 8090$", text):
    sys.exit("port rewrite failed")

with open(DST, "w", encoding="utf-8") as fh:
    fh.write(text)

import os
os.chmod(DST, 0o640)
try:
    os.chown(DST, 0, 991)
except PermissionError:
    pass

print("private config: allowed providers =", ",".join(sorted(allowed)))
print("private config: written", DST)
