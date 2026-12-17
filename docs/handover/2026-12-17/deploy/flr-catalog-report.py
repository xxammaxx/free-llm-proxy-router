#!/usr/bin/env python3
"""Generate a provider/model report from the free-LLM catalog.

Joins catalog.json (model level facts discovered by free-llm-scan) with
provider-policy.json (provider level quota, reset, access and privacy facts
maintained locally) and emits JSON + Markdown.

Capability flags are keyword heuristics from the bundled capabilities.yaml,
not verified provider metadata; they are labelled as such in the output.
"""
import argparse
import datetime as dt
import json
import os
import re
import sys


def parse_capabilities(path):
    """Parse the simple '- capability: x / keywords: [..]' YAML without PyYAML."""
    caps = {}
    current = None
    try:
        with open(path, "r", encoding="utf-8") as fh:
            for raw in fh:
                line = raw.strip()
                m = re.match(r"^- capability:\s*(\S+)", line)
                if m:
                    current = m.group(1)
                    caps.setdefault(current, [])
                    continue
                m = re.match(r"^keywords:\s*\[(.*)\]", line)
                if m and current:
                    caps[current] = [k.strip().strip('"\'') for k in m.group(1).split(",") if k.strip()]
    except OSError:
        pass
    return caps


def matches(name, keywords):
    low = name.lower()
    return any(k.lower() in low for k in keywords)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--catalog", required=True)
    ap.add_argument("--policy", required=True)
    ap.add_argument("--capabilities", required=True)
    ap.add_argument("--outdir", required=True)
    args = ap.parse_args()

    with open(args.catalog, "r", encoding="utf-8") as fh:
        catalog = json.load(fh)
    with open(args.policy, "r", encoding="utf-8") as fh:
        policy = json.load(fh)
    caps = parse_capabilities(args.capabilities)

    providers = policy.get("providers", {})
    entries = catalog.get("entries", [])
    now = dt.datetime.now(dt.timezone.utc)

    rows = []
    for e in entries:
        pid = e.get("provider_id", "?")
        mid = e.get("model_id", "?")
        pol = providers.get(pid, {})
        privacy = pol.get("privacy", {}) or {}
        last = e.get("last_verified_at") or e.get("discovered_at")
        age_h = None
        if last:
            try:
                ts = dt.datetime.fromisoformat(last.replace("Z", "+00:00"))
                age_h = round((now - ts).total_seconds() / 3600.0, 1)
            except ValueError:
                pass
        rows.append({
            "provider_id": pid,
            "provider_name": pol.get("name", pid),
            "model": mid,
            "tier_type": e.get("tier_type", "free"),
            "offering_category": pol.get("category", "unclassified"),
            "context_window": e.get("context_window"),
            "coding_capable_heuristic": matches(mid, caps.get("code", [])) or "coder" in mid.lower(),
            "tool_calling_heuristic": matches(mid, caps.get("function_calling", [])),
            "free_quota": pol.get("free_quota"),
            "quota_reset": pol.get("quota_reset"),
            "access_requirements": pol.get("access_requirements"),
            "privacy_posture": privacy.get("posture", "unknown"),
            "privacy_note": privacy.get("note"),
            "private_repos_ok": bool(privacy.get("private_repos_ok", False)),
            "signup_url": pol.get("signup_url"),
            "availability": "listed_free" if e.get("is_free") else "not_free",
            "last_checked": last,
            "last_checked_age_hours": age_h,
            "experimental_or_limited": bool(pol.get("experimental_or_limited", False)),
        })

    rows.sort(key=lambda r: (r["provider_id"], r["model"]))
    by_cat = {}
    for r in rows:
        by_cat.setdefault(r["offering_category"], 0)
        by_cat[r["offering_category"]] += 1

    out = {
        "generated_at": now.isoformat(),
        "catalog_updated_at": catalog.get("updated_at"),
        "catalog_version": catalog.get("version"),
        "model_count": len(rows),
        "provider_count": len(providers),
        "models_by_offering_category": by_cat,
        "heuristic_disclaimer": "coding_capable_heuristic and tool_calling_heuristic are "
                               "keyword matches, not verified provider capability metadata",
        "models": rows,
    }

    os.makedirs(args.outdir, exist_ok=True)
    json_path = os.path.join(args.outdir, "catalog-report.json")
    with open(json_path, "w", encoding="utf-8") as fh:
        json.dump(out, fh, indent=2)

    md = []
    md.append("# Free LLM catalog report\n")
    md.append(f"- generated: {out['generated_at']}")
    md.append(f"- catalog updated: {out['catalog_updated_at']} (version {out['catalog_version']})")
    md.append(f"- models: {out['model_count']} across {len(providers)} known providers")
    md.append(f"- by offering category: {json.dumps(by_cat, sort_keys=True)}")
    md.append("")
    md.append("| Provider | Model | Category | Context | Coding* | Tools* | Free quota | Reset | Privacy | Private-OK | Last checked |")
    md.append("|---|---|---|---|---|---|---|---|---|---|---|")
    for r in rows:
        md.append("| {p} | {m} | {c} | {ctx} | {code} | {tools} | {q} | {rst} | {priv} | {pok} | {lc} |".format(
            p=r["provider_name"], m=r["model"], c=r["offering_category"],
            ctx=r["context_window"] or "?", code="yes" if r["coding_capable_heuristic"] else "?",
            tools="yes" if r["tool_calling_heuristic"] else "?",
            q=(r["free_quota"] or "?").replace("|", "/"),
            rst=(r["quota_reset"] or "?").replace("|", "/"),
            priv=r["privacy_posture"], pok="yes" if r["private_repos_ok"] else "no",
            lc=r["last_checked"] or "?"))
    md.append("")
    md.append("\\* keyword heuristics from capabilities.yaml, not verified provider metadata.")
    with open(os.path.join(args.outdir, "catalog-report.md"), "w", encoding="utf-8") as fh:
        fh.write("\n".join(md) + "\n")

    print(f"report: wrote {len(rows)} models to {args.outdir}/catalog-report.{{json,md}}")


if __name__ == "__main__":
    sys.exit(main())
