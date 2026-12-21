#!/usr/bin/env bash
# Add or rotate one entry in the existing systemd credential on CachyOS.
set -euo pipefail

if [[ $EUID != 0 || $# != 1 || ! "$1" =~ ^[A-Z_][A-Z0-9_]*$ ]]; then
    echo "Usage: sudo bash $0 PROVIDER_API_KEY_ENV_NAME" >&2
    exit 2
fi
name=$1
config=/etc/free-llm-proxy-router/config.yaml
directory=/etc/credstore.encrypted/free-llm-router
credential=$directory/providers.env.cred
declared=$(sed -nE 's/^[[:space:]]*api_key_env:[[:space:]]*"?([A-Z_][A-Z0-9_]*)"?[[:space:]]*(#.*)?$/\1/p' "$config")
if ! grep -Fxq -- "$name" <<< "$declared"; then
    echo "No provider declares this environment name in the installed router configuration." >&2
    exit 1
fi

umask 077
exec 9>/run/lock/free-llm-router-provider-credentials.lock
flock -w 15 9
working=$(mktemp -d /run/free-llm-router-keys.XXXXXX)
stage=$(mktemp -d "$directory/.update.XXXXXX")
cleanup() {
    for file in "$working/current.env" "$working/updated.env" "$stage/providers.env.cred"; do
        if [[ -f $file ]]; then unlink -- "$file"; fi
    done
    rmdir -- "$working" "$stage"
}
trap cleanup EXIT

systemd-creds decrypt --name=providers.env "$credential" "$working/current.env"
IFS= read -r -s -p "Provider API key: " key </dev/tty
printf '\n' >/dev/tty
if [[ -z $key || $key == *$'\r'* ]]; then
    echo "A nonempty single-line key is required." >&2
    exit 1
fi
awk -v prefix="$name=" 'index($0, prefix) != 1' "$working/current.env" > "$working/updated.env"
printf '%s=%s\n' "$name" "$key" >> "$working/updated.env"
unset key
systemd-creds encrypt --name=providers.env "$working/updated.env" "$stage/providers.env.cred"
chmod 0600 "$stage/providers.env.cred"
mv -Tf -- "$stage/providers.env.cred" "$credential"
printf 'Credential updated for %s. The running service reads it on its next start.\n' "$name"
