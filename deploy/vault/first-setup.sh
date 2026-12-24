#!/usr/bin/env bash
# Prepares the new Vault of a dev, test or training copy.
#   first-setup.sh <copy>
# The key and the administrator's access are saved beside the settings of the
# copy. That is fine for samples and never done in live, see README.md.
set -euo pipefail
. "$(dirname "$0")/common.sh"
umask 077
wait_for_vault
answer=$(in_vault vault operator init -key-shares=1 -key-threshold=1 -format=json | tr -d ' \n')
mkdir -p "$home/vault"
sed -E 's/.*"unseal_keys_b64":\["([^"]+)".*/\1/' <<< "$answer" > "$home/vault/unseal"
sed -E 's/.*"root_token":"([^"]+)".*/\1/' <<< "$answer" > "$home/vault/administrator"
"$vault_folder/unseal.sh" "$copy"
in_vault sh -ec '
  vault audit enable file file_path=stdout   # who used which key, values hashed
  vault auth enable approle
  vault secrets enable transit
  vault secrets enable database
  vault secrets enable -path=secret -version=2 kv
' > /dev/null
