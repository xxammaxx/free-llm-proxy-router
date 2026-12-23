#!/usr/bin/env bash
# Update the existing CachyOS systemd units with the two modes of this build.
set -euo pipefail

if [[ $EUID != 0 || $# != 1 ]]; then
    echo "Usage: sudo $0 /absolute/path/to/free-llm-proxy" >&2
    exit 2
fi

candidate=$(realpath -- "$1")
backend=/usr/local/lib/free-llm-router-task/free-llm-proxy
override_dir=/etc/systemd/system/free-llm-router-frontend.service.d
override=$override_dir/30-router-tailnet.conf
encrypted=/etc/credstore.encrypted/free-llm-router/router-auth.cred
units=(free-llm-router.service free-llm-router-frontend.service)
for unit in "${units[@]}"; do
    systemctl is-active --quiet "$unit"
done
test -x "$candidate" && test -f "$backend" && test -r "$encrypted"
"$candidate" tailnet --help >/dev/null
address=$(tailscale ip -4)
[[ $address =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]
ip -o -4 addr show dev tailscale0 | awk '{sub(/\/.*/, "", $4); print $4}' | grep -Fxq "$address"

umask 077
backup=$(mktemp -d /var/backups/free-llm-router.XXXXXX)
cp -a -- "$backend" "$backup/proxy"
if [[ -f $override ]]; then
    cp -a -- "$override" "$backup/frontend.conf"
fi
mkdir -p "$override_dir"
staged=$(mktemp "${backend}.update.XXXXXX")
staged_override=$(mktemp "$override_dir/.frontend.XXXXXX")
changed=false
finish() {
    rc=$?
    trap - EXIT
    if [[ $rc != 0 && $changed == true ]]; then
        cp -a -- "$backup/proxy" "$staged"
        mv -Tf -- "$staged" "$backend"
        if [[ -f $backup/frontend.conf ]]; then
            cp -a -- "$backup/frontend.conf" "$override"
        else
            rm -f -- "$override"
        fi
        systemctl daemon-reload && systemctl restart "${units[@]}" ||
            echo "Rollback requires an administrator to check the services." >&2
    fi
    rm -f -- "$staged" "$staged_override"
    exit "$rc"
}
trap finish EXIT
install -m 0755 -o root -g root -- "$candidate" "$staged"
cat > "$staged_override" <<UNIT
[Service]
LoadCredentialEncrypted=router-auth:$encrypted
ExecStart=
ExecStart=$backend tailnet --listen $address:8080 --backend 127.0.0.1:8081
UNIT
chmod 0644 "$staged_override"
changed=true
mv -Tf -- "$staged" "$backend"
mv -Tf -- "$staged_override" "$override"
systemctl daemon-reload
systemctl restart "${units[@]}"

base=http://$address:8080
curl --noproxy '*' --fail --silent --retry 5 --retry-connrefused --max-time 3 "$base/health" >/dev/null
[[ $(curl --noproxy '*' --silent --output /dev/null --write-out '%{http_code}' --max-time 3 "$base/v1/models") == 401 ]]
[[ $(curl --noproxy '*' --silent --output /dev/null --write-out '%{http_code}' --max-time 3 "$base/api/v1/status") == 404 ]]

python3 - "$base" <<'PYTHON'
import json
import pathlib
import sys
import urllib.request

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None

base = sys.argv[1]
credential = pathlib.Path("/run/credentials/free-llm-router-frontend.service/router-auth")
token = credential.read_text().strip()
client = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect)
request = urllib.request.Request(base + "/v1/models", headers={"Authorization": "Bearer " + token})
with client.open(request, timeout=5) as response:
    payload = json.loads(response.read(4 * 1024 * 1024))
    if payload.get("object") != "list" or not isinstance(payload.get("data"), list):
        raise SystemExit("authenticated model listing is invalid")
PYTHON

printf 'CachyOS router updated. Backup is in %s\n' "$backup"
