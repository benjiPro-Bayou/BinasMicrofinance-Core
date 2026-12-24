#!/usr/bin/env bash
# Opens the Vault after a restart.
#   unseal.sh <copy>
# In live, three of five people do this together. Each gives the own part, on
# the own computer; it goes to every server that is closed:
#   base64 -d hana.part | gpg -d | unseal.sh live
# In the very first setup the second and third server join when the first one is
# open. Then all three people do it once more.
set -euo pipefail
. "$(dirname "$0")/common.sh"
if [ -n "$servers" ]; then
  read -r part || [ -n "$part" ] # gpg gives no end of line
  for server in $servers; do
    name=${server#https://}
    # The part goes in as a file on the input, so no list of programs shows it.
    printf '{"key": "%s"}' "$part" | VAULT_TOKEN='' one_server "$server" vault write -format=json sys/unseal - 2> /dev/null |
      python3 -c '
import json, sys
try:
    answer = json.load(sys.stdin)
    answer = answer.get("data") or answer
except ValueError:
    sys.exit("%s: does not take the part; is it running, and has it joined?" % sys.argv[1])
print(sys.argv[1] + (": %s of %s parts" % (answer["progress"], answer["t"]) if answer["sealed"] else ": open"))' "${name%:*}" || true
  done
  exit
fi
wait_for_vault
in_vault sh -c 'read -r key && vault write -field=sealed sys/unseal key="$key"' < "$home/vault/unseal" > /dev/null
for _ in $(seq 60); do
  in_vault vault read sys/storage/raft/configuration > /dev/null 2>&1 && exit 0
  sleep 0.5
done
echo "the Vault stays closed" >&2
exit 1
