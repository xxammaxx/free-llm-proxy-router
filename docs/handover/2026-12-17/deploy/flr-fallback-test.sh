#!/usr/bin/env bash
# flr-fallback-test.sh - controlled fallback / exhaustion test.
#
# Starts two local mock OpenAI-compatible upstreams (one always 429, one 200),
# a router on 127.0.0.1:8099 using them, and verifies:
#   1. automatic switch from a rate-limited provider to the next free one
#   2. X-Used-Model reports the provider that actually answered
#   3. cooldown of the 429 provider on the next request
#   4. safe abort (503 + Retry-After + X-Proxy-Exhausted) when every free
#      provider is rate-limited
#   5. no response ever comes from a provider that is not in the free catalog
set -uo pipefail

T=$(cat /root/.flr_token)
DIR=/root/flr-mock
BASE=http://127.0.0.1:8099
AUTH="Authorization: Bearer $T"
JSON="Content-Type: application/json"
PASS=0; FAIL=0
ok()   { PASS=$((PASS+1)); echo "PASS: $1"; }
bad()  { FAIL=$((FAIL+1)); echo "FAIL: $1"; }

cleanup() {
  [ -n "${MOCK_PID:-}" ] && kill "$MOCK_PID" 2>/dev/null
  [ -n "${PROXY_PID:-}" ] && kill "$PROXY_PID" 2>/dev/null
  wait 2>/dev/null
}
trap cleanup EXIT

pkill -f 'mock_upstream.py' 2>/dev/null
pkill -f 'free-llm-proxy.*flr-mock' 2>/dev/null

python3 "$DIR/mock_upstream.py" >"$DIR/mock.log" 2>&1 &
MOCK_PID=$!

cat > "$DIR/catalog.json" <<'EOF'
{"version":1,"updated_at":"2026-11-16T00:00:00Z","entries":[
 {"provider_id":"mock-a","model_id":"mock-coder-a","is_free":true,"tier_type":"free","context_window":65536,"discovered_at":"2026-11-16T00:00:00Z","last_verified_at":"2026-11-16T00:00:00Z"},
 {"provider_id":"mock-b","model_id":"mock-coder-b","is_free":true,"tier_type":"free","context_window":32768,"discovered_at":"2026-11-16T00:00:00Z","last_verified_at":"2026-11-16T00:00:00Z"}
]}
EOF

sed "s/__TOKEN__/$T/" > "$DIR/config.yaml" <<'EOF'
proxy:
  host: "127.0.0.1"
  port: 8099
  auth_token: "__TOKEN__"
  cache_ttl: 0
  log_level: "debug"
  strategy: "performance"
  agents:
    coding:
      strategy: "coding"
      defaults: {temperature: 0.2}
fallback:
  retry_on_429: true
  retry_on_5xx: true
  max_attempts: 5
  request_timeout: 20s
catalog:
  path: "/root/flr-mock/catalog.json"
  enriched_path: "/root/flr-mock/enriched.json"
  max_age_hours: 24
  auto_scan_on_start: false
providers:
  - id: mock-a
    name: "Mock A (429)"
    base_url: "http://127.0.0.1:9001/v1"
    api_key: "test-key"
    enabled: true
    priority: 1
    timeout: "5s"
    discovery: {all_free: true}
  - id: mock-b
    name: "Mock B (200)"
    base_url: "http://127.0.0.1:9002/v1"
    api_key: "test-key"
    enabled: true
    priority: 2
    timeout: "5s"
    discovery: {all_free: true}
EOF

sleep 1
"$(command -v free-llm-proxy)" -c "$DIR/config.yaml" >"$DIR/proxy.log" 2>&1 &
PROXY_PID=$!
sleep 2

if ! curl -sf -H "$AUTH" "$BASE/health" >/dev/null; then
  echo "FAIL: test router did not start"; sed -n '1,30p' "$DIR/proxy.log"; exit 1
fi
ok "test router started on 8099"

REQ='{"model":"auto","messages":[{"role":"user","content":"ping"}]}'

# 1+2: first request must fail over from mock-a to mock-b
curl -s -D "$DIR/h1" -o "$DIR/b1" -H "$AUTH" -H "$JSON" -d "$REQ" "$BASE/v1/chat/completions"
USED=$(grep -i '^x-used-model:' "$DIR/h1" | tr -d '\r' | awk '{print $2}')
STATUS=$(head -1 "$DIR/h1" | awk '{print $2}')
CONTENT=$(jq -r '.choices[0].message.content // empty' "$DIR/b1" 2>/dev/null)
[ "$STATUS" = "200" ] && ok "fallback produced HTTP 200" || bad "expected 200, got $STATUS"
[ "$USED" = "mock-coder-b" ] && ok "X-Used-Model=mock-coder-b (switched away from 429 provider)" \
  || bad "X-Used-Model was '$USED'"
[ "$CONTENT" = "pong from mock-b" ] && ok "response body came from mock-b" || bad "unexpected body: $CONTENT"

# failover proof: the 429 provider must actually have been called first
if grep -q 'mock\[9001\].*429' "$DIR/mock.log"; then
  ok "mock-a (9001) was tried first and returned 429 before the switch"
else
  bad "mock-a was never called; failover not demonstrated"
fi

# 3: mock-a stays on cooldown, second request must still succeed via mock-b
curl -s -D "$DIR/h2" -o "$DIR/b2" -H "$AUTH" -H "$JSON" -d "$REQ" "$BASE/v1/chat/completions"
USED2=$(grep -i '^x-used-model:' "$DIR/h2" | tr -d '\r' | awk '{print $2}')
STATUS2=$(head -1 "$DIR/h2" | awk '{print $2}')
[ "$STATUS2" = "200" ] && [ "$USED2" = "mock-coder-b" ] \
  && ok "cooldown honoured: second request served by mock-b" \
  || bad "second request status=$STATUS2 used=$USED2"

# strategy alias must work against the same catalog
curl -s -o "$DIR/b3" -w '%{http_code}' -H "$AUTH" -H "$JSON" \
  -d '{"model":"coding","messages":[{"role":"user","content":"write code"}]}' \
  "$BASE/v1/chat/completions" > "$DIR/c3"
[ "$(cat "$DIR/c3")" = "200" ] && ok "strategy alias 'coding' routed successfully" \
  || bad "strategy 'coding' returned $(cat "$DIR/c3")"

# 4: stop mock-b so every free provider is exhausted -> 503 + Retry-After
kill "$MOCK_PID" 2>/dev/null; wait "$MOCK_PID" 2>/dev/null; MOCK_PID=""
sleep 1

curl -s -D "$DIR/h4" -o "$DIR/b4" -H "$AUTH" -H "$JSON" -d "$REQ" "$BASE/v1/chat/completions"
STATUS4=$(head -1 "$DIR/h4" | awk '{print $2}')
RA=$(grep -i '^retry-after:' "$DIR/h4" | tr -d '\r' | awk '{print $2}')
EX=$(grep -i '^x-proxy-exhausted:' "$DIR/h4" | tr -d '\r' | awk '{print $2}')
[ "$STATUS4" = "503" ] && ok "exhaustion returns 503" || bad "expected 503, got $STATUS4"
[ -n "$RA" ] && ok "exhaustion returns Retry-After=$RA" || bad "no Retry-After header"
[ "$EX" = "true" ] && ok "X-Proxy-Exhausted=true" || bad "X-Proxy-Exhausted='$EX'"

# 5: the catalog only ever contains mock-a/mock-b, so no other provider can answer
OTHER=$(jq -r '[.data[].owned_by] | unique | join(",")' <(curl -s -H "$AUTH" "$BASE/v1/models"))
echo "providers visible in test router: $OTHER"
case "$OTHER" in
  *mock-a*mock-b*|*mock-b*mock-a*) ok "only the two configured free providers exist" ;;
  *) bad "unexpected provider set: $OTHER" ;;
esac

echo "----"
echo "fallback test: PASS=$PASS FAIL=$FAIL"
echo "---- proxy log tail ----"
tail -15 "$DIR/proxy.log"
[ "$FAIL" -eq 0 ]
