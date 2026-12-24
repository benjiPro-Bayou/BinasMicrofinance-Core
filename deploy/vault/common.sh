# Shared by the scripts here. Sets: home, compose, and "in_vault" to run a
# command of the Vault with the key of its administrator.
copy=${1:?which copy}
home=${BINAS_HOME:-$HOME/.binas}/$copy
vault_folder=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
compose=(docker compose --env-file "$home/env" -f "$vault_folder/../docker/compose.yaml")
in_vault() {
  # The key goes in through the environment of docker, so no list of running
  # programs shows it.
  VAULT_TOKEN=${VAULT_TOKEN:-$(cat "$home/vault/administrator" 2> /dev/null || true)} \
    "${compose[@]}" exec -T -e VAULT_TOKEN -e VAULT_ADDR=http://127.0.0.1:8200 vault "$@"
}
wait_for_vault() { # until it answers, open or closed
  for _ in $(seq 60); do
    local state=0
    in_vault vault status > /dev/null 2>&1 || state=$?
    [ "$state" = 0 ] || [ "$state" = 2 ] && return 0
    sleep 0.5
  done
  echo "the Vault does not answer" >&2
  return 1
}
