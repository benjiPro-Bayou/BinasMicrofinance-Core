#!/usr/bin/env bash
# Puts a backup into a new, empty Vault, for example on a new machine. The
# Vault is then opened with the key of the old one.
#   restore.sh <copy> <file>
set -euo pipefail
. "$(dirname "$0")/common.sh"
file=${2:?which backup}
umask 077
wait_for_vault
if grep -Eq '^initialized +true' <<< "$(in_vault vault read sys/seal-status 2> /dev/null || true)"; then
  echo "this Vault is not empty" >&2
  exit 1
fi
# A new Vault first needs a key of its own. It is used here and forgotten.
answer=$(in_vault vault operator init -key-shares=1 -key-threshold=1 -format=json | tr -d ' \n')
key=$(sed -E 's/.*"unseal_keys_b64":\["([^"]+)".*/\1/' <<< "$answer")
token=$(sed -E 's/.*"root_token":"([^"]+)".*/\1/' <<< "$answer")
in_vault sh -c 'read -r key && vault write -field=sealed sys/unseal key="$key"' <<< "$key" > /dev/null
for _ in $(seq 60); do
  VAULT_TOKEN=$token in_vault vault read sys/storage/raft/configuration > /dev/null 2>&1 && break
  sleep 0.5
done
VAULT_TOKEN=$token in_vault sh -ec 'f=$(mktemp); trap "rm -f $f" EXIT; cat > "$f"; vault operator raft snapshot restore -force "$f"' < "$file" > /dev/null
for _ in $(seq 60); do # it closes itself when the backup is in
  grep -Eq '^Sealed +true' <<< "$(in_vault vault status 2> /dev/null || true)" && break
  sleep 0.5
done
if [ -n "$servers" ]; then
  echo "the backup is in; now three of the five people open the Vault: unseal.sh"
  exit
fi
"$vault_folder/unseal.sh" "$copy"
echo "the Vault of $copy is back"
