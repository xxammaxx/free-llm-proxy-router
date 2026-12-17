#!/usr/bin/env bash
# flr-catalog-refresh.sh - daily free-model catalog refresh with change detection.
#
# Runs the upstream scanner, compares the new catalog against the previous one,
# writes a machine-readable diff, and regenerates the provider/model report.
# The scanner is called with --keep-unscanned so a provider outage or a missing
# key never wipes entries that were discovered earlier.
set -euo pipefail

CONFIG=/etc/free-llm-proxy-router/config.yaml
STATE=/var/lib/free-llm-proxy-router/.free-llm-proxy-router
CATALOG=$STATE/catalog.json
HIST=/var/lib/free-llm-proxy-router/catalog-history
REPORTS=/var/lib/free-llm-proxy-router/reports
POLICY=/etc/free-llm-proxy-router/provider-policy.json

mkdir -p "$HIST" "$REPORTS"
TS=$(date -u +%Y%m%dT%H%M%SZ)
PREV="$HIST/catalog-$TS-before.json"
DIFF="$HIST/diff-$TS.json"
LOG="$HIST/history.log"

if [ -f "$CATALOG" ]; then
  cp "$CATALOG" "$PREV"
else
  printf '{"version":1,"entries":[]}\n' > "$PREV"
fi

echo "catalog-refresh: scanning providers (config=$CONFIG)"
set +e
SCAN_OUT=$(free-llm-scan update --keep-unscanned --config "$CONFIG" 2>&1)
SCAN_RC=$?
set -e
printf '%s\n' "$SCAN_OUT" | sed 's/^/scan: /'
if [ "$SCAN_RC" -ne 0 ]; then
  echo "catalog-refresh: scan failed rc=$SCAN_RC - previous catalog left untouched"
  printf '%s SCAN_FAILED rc=%s before=%s\n' "$TS" "$SCAN_RC" \
    "$(jq '.entries|length' "$PREV" 2>/dev/null || echo '?')" >> "$LOG"
  exit "$SCAN_RC"
fi

if [ ! -f "$CATALOG" ]; then
  echo "catalog-refresh: scanner produced no catalog at $CATALOG"
  exit 1
fi

# --- restrict the catalog to providers that are enabled in the config --------
# The scanner keeps previous entries for providers that returned nothing, which
# is right for a temporary outage or a missing key. Entries of providers that
# are disabled in the config must not stay in the catalog, otherwise a retired
# or untrusted provider would still be advertised through /v1/models.
ENABLED=$(awk '
  /^providers:/ { inp=1; next }
  inp && /^  - id:/ { id=$3; en=0 }
  inp && /^    enabled: true/ { print id }
' "$CONFIG" | sort -u)

if [ -z "$ENABLED" ]; then
  echo "catalog-refresh: no enabled provider found in $CONFIG - refusing to prune catalog"
  exit 1
fi

ENABLED_JSON=$(printf '%s\n' "$ENABLED" | jq -R -s 'split("\n") | map(select(length > 0))')
BEFORE_FILTER=$(jq '.entries | length' "$CATALOG")
jq --argjson enabled "$ENABLED_JSON" \
   '.entries |= map(select(.provider_id as $p | $enabled | index($p)))' \
   "$CATALOG" > "$CATALOG.tmp" && mv "$CATALOG.tmp" "$CATALOG"
AFTER_FILTER=$(jq '.entries | length' "$CATALOG")
DROPPED=$((BEFORE_FILTER - AFTER_FILTER))
if [ "$DROPPED" -gt 0 ]; then
  echo "catalog-refresh: pruned $DROPPED entries from disabled providers (kept: $(echo $ENABLED | tr ' ' ','))"
fi

# --- change detection -------------------------------------------------------
jq -n \
  --slurpfile old "$PREV" \
  --slurpfile new "$CATALOG" \
  --arg ts "$TS" '
  def norm: (.provider_id // "?") + "/" + (.model_id // "?");
  ($old[0].entries // []) as $o |
  ($new[0].entries // []) as $n |
  ($o | map(norm)) as $ok |
  ($n | map(norm)) as $nk |
  {
    generated_at: $ts,
    catalog_version: ($new[0].version // null),
    catalog_updated_at: ($new[0].updated_at // null),
    before_count: ($o | length),
    after_count: ($n | length),
    added_count: ([$n[] | select((norm) as $k | $ok | index($k) | not)] | length),
    removed_count: ([$o[] | select((norm) as $k | $nk | index($k) | not)] | length),
    added: ([$n[] | select((norm) as $k | $ok | index($k) | not)
             | {provider: .provider_id, model: .model_id, tier_type: .tier_type,
                context_window: .context_window}] | sort_by(.provider, .model)),
    removed: ([$o[] | select((norm) as $k | $nk | index($k) | not)
               | {provider: .provider_id, model: .model_id, tier_type: .tier_type,
                  context_window: .context_window}] | sort_by(.provider, .model))
  }' > "$DIFF"

ADDED=$(jq -r '.added_count' "$DIFF")
REMOVED=$(jq -r '.removed_count' "$DIFF")
BEFORE=$(jq -r '.before_count' "$DIFF")
AFTER=$(jq -r '.after_count' "$DIFF")

printf '%s catalog entries before=%s after=%s added=%s removed=%s\n' \
  "$TS" "$BEFORE" "$AFTER" "$ADDED" "$REMOVED" >> "$LOG"
echo "catalog-refresh: entries before=$BEFORE after=$AFTER added=$ADDED removed=$REMOVED diff=$DIFF"
if [ "$ADDED" -gt 0 ]; then
  jq -r '.added[] | "catalog-refresh: NEW      \(.provider)/\(.model)"' "$DIFF"
fi
if [ "$REMOVED" -gt 0 ]; then
  jq -r '.removed[] | "catalog-refresh: GONE     \(.provider)/\(.model)"' "$DIFF"
fi

# --- report -----------------------------------------------------------------
if [ -x /usr/local/bin/flr-catalog-report.py ] && [ -f "$POLICY" ]; then
  /usr/local/bin/flr-catalog-report.py \
    --catalog "$CATALOG" --policy "$POLICY" \
    --capabilities /usr/lib/free-llm-proxy-router/configs/capabilities.yaml \
    --outdir "$REPORTS" || echo "catalog-refresh: report generation failed (non-fatal)"
else
  echo "catalog-refresh: report generator or policy missing - skipped"
fi

# --- retention --------------------------------------------------------------
find "$HIST" -maxdepth 1 -name 'catalog-*-before.json' -mtime +14 -delete 2>/dev/null || true
find "$HIST" -maxdepth 1 -name 'diff-*.json' -mtime +180 -delete 2>/dev/null || true

echo "catalog-refresh: done"
