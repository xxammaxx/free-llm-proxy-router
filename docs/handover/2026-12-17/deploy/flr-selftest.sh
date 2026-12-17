#!/usr/bin/env bash
# flr-selftest.sh - acceptance checks for the local free-llm-proxy-router install.
# Reads the bearer token from /root/.flr_token and never prints it.
set -uo pipefail
T=$(cat /root/.flr_token)
A="Authorization: Bearer $T"
B=http://127.0.0.1:8080
P=http://127.0.0.1:8090

echo "== version =="
dpkg-query -W -f='${Package} ${Version}\n' free-llm-proxy-router

echo "== services =="
for u in free-llm-proxy free-llm-proxy-private free-llm-catalog.timer; do
  printf '%-28s active=%s enabled=%s\n' "$u" "$(systemctl is-active $u)" "$(systemctl is-enabled $u 2>/dev/null)"
done

echo "== listeners =="
ss -lntp | awk '/:8080|:8090|:8081/ {print $4, $6}'

echo "== health =="
printf '8080 %s\n' "$(curl -s -H "$A" $B/health)"
printf '8090 %s\n' "$(curl -s -H "$A" $P/health)"

echo "== auth (expect 401) =="
printf 'no-token  %s\n' "$(curl -s -o /dev/null -w '%{http_code}' $B/v1/models)"
printf 'bad-token %s\n' "$(curl -s -o /dev/null -w '%{http_code}' -H 'Authorization: Bearer nope' $B/v1/models)"
printf 'token     %s\n' "$(curl -s -o /dev/null -w '%{http_code}' -H "$A" $B/v1/models)"

echo "== models =="
curl -s -H "$A" $B/v1/models > /tmp/models.json
printf 'total_entries %s\n' "$(jq '.data|length' /tmp/models.json)"
printf 'has_auto=%s has_coding=%s\n' \
  "$(jq '[.data[].id]|index("auto")!=null' /tmp/models.json)" \
  "$(jq '[.data[].id]|index("coding")!=null' /tmp/models.json)"
printf 'providers: '; jq -r '[.data[]|select(.owned_by!="free-llm-proxy-router")|.owned_by]|group_by(.)|map("\(.[0])=\(length)")|join(" ")' /tmp/models.json
printf 'router_aliases: '; jq -r '[.data[]|select(.owned_by=="free-llm-proxy-router")|.id]|join(",")' /tmp/models.json

echo "== chat without provider keys (expect 503 + Retry-After) =="
curl -s -D /tmp/h.txt -o /tmp/b.json -H "$A" -H 'Content-Type: application/json' \
  -d '{"model":"auto","messages":[{"role":"user","content":"ping"}]}' $B/v1/chat/completions
grep -iE '^HTTP/|^retry-after:|^x-proxy-exhausted:' /tmp/h.txt | tr -d '\r'
printf 'body: '; head -c 200 /tmp/b.json; echo

echo "== private profile provider set =="
awk '/^  - id:/{id=$3} /^    enabled: true/{printf "%s ", id}' /etc/free-llm-proxy-router/config-private.yaml; echo

echo "== catalog =="
C=/var/lib/free-llm-proxy-router/.free-llm-proxy-router/catalog.json
ls -l "$C" | awk '{print $1, $3, $4, $5, $6, $7, $8}'
jq -r '"entries=\(.entries|length) updated_at=\(.updated_at)"' "$C"
printf 'age_hours=%s\n' "$(python3 -c "import json,datetime as d;u=json.load(open('$C'))['updated_at'];t=d.datetime.fromisoformat(u.replace('Z','+00:00'));print(round((d.datetime.now(d.timezone.utc)-t).total_seconds()/3600,1))")"

echo "== timer =="
systemctl list-timers free-llm-catalog.timer --no-pager | sed -n '1,2p'

echo "== units hardening =="
systemd-analyze security free-llm-proxy.service --no-pager 2>/dev/null | tail -1 || echo "systemd-analyze unavailable"
