#!/usr/bin/env bash
# Opens the Vault of a dev, test or training copy after a restart. In live,
# three of five people do this together, each with an own part of the key.
#   unseal.sh <copy>
set -euo pipefail
. "$(dirname "$0")/common.sh"
wait_for_vault
in_vault sh -c 'read -r key && vault write -field=sealed sys/unseal key="$key"' < "$home/vault/unseal" > /dev/null
for _ in $(seq 60); do
  in_vault vault read sys/storage/raft/configuration > /dev/null 2>&1 && exit 0
  sleep 0.5
done
echo "the Vault stays closed" >&2
exit 1
