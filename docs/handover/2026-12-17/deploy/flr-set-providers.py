#!/usr/bin/env python3
"""Set enabled: true/false for exact provider ids in a router config.

Usage: flr-set-providers.py <config> <true|false> id1 id2 ...
Only the enabled flag of the named provider blocks is touched.
"""
import re
import sys

path, flag, *ids = sys.argv[1:]
if flag not in ("true", "false") or not ids:
    sys.exit("usage: flr-set-providers.py <config> <true|false> id...")

with open(path, "r", encoding="utf-8") as fh:
    lines = fh.readlines()

current = None
changed = []
for i, line in enumerate(lines):
    m = re.match(r"^  - id:\s*(\S+)\s*$", line)
    if m:
        current = m.group(1)
    elif re.match(r"^\S", line) and not line.startswith("#"):
        current = None
    if current in ids and re.match(r"^    enabled:", line):
        lines[i] = "    enabled: %s\n" % flag
        changed.append(current)

if sorted(set(changed)) != sorted(set(ids)):
    sys.exit("not all ids found: changed=%s" % sorted(set(changed)))
with open(path, "w", encoding="utf-8") as fh:
    fh.writelines(lines)
print("providers set to enabled=%s: %s" % (flag, ",".join(ids)))
