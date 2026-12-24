# Shared by the scripts here. Sets: home, compose, and "in_vault" to run a
# command of the Vault with the key of its administrator. In live, "home" is the
# folder "live" that plan.py made for the computer of the administrators.
copy=${1:?which copy}
home=${BINAS_HOME:-$HOME/.binas}/$copy
vault_folder=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
compose=(docker compose --env-file "$home/env" -f "$vault_folder/../docker/compose.yaml")
setting() { sed -n "s/^$1=\"\(.*\)\"/\1/p" "$home/env"; }
servers=${BINAS_VAULT_SERVERS:-$(setting BINAS_VAULT_SERVERS)} # only in live
in_vault() {
  if [ -n "$servers" ]; then
    in_live_vault "$@"
    return
  fi
  # The key goes in through the environment of docker, so no list of running
  # programs shows it.
  VAULT_TOKEN=${VAULT_TOKEN:-$(cat "$home/vault/administrator" 2> /dev/null || true)} \
    "${compose[@]}" exec -T -e VAULT_TOKEN -e VAULT_ADDR=http://127.0.0.1:8200 vault "$@"
}
# Live: the program runs here and asks a server over the network. VAULT_SERVER
# chooses one, else the one in charge is asked: only that one gives a backup.
one_server() { # address, command
  local address=$1 names=()
  shift
  if [ -z "${BINAS_NETWORK:-}" ]; then
    while read -r ip name; do names+=(--add-host "$name:$ip"); done < "$home/names"
  fi
  VAULT_TOKEN=${VAULT_TOKEN:-$(cat "$home/vault/administrator" 2> /dev/null || true)} \
    docker run --rm -i --network "${BINAS_NETWORK:-host}" ${names[@]+"${names[@]}"} --cap-drop ALL --user "$(id -u)" \
      -v "$home/authority.pem:/authority.pem:ro" -e VAULT_CACERT=/authority.pem -e VAULT_ADDR="$address" -e VAULT_TOKEN -e HOME=/tmp \
      --entrypoint "" hashicorp/vault:2.2.3 "$@"
}
in_live_vault() {
  local server state
  if [ -z "${VAULT_SERVER:-}" ]; then
    for server in $servers; do
      state=$(VAULT_TOKEN='' one_server "$server" vault status < /dev/null 2> /dev/null || true)
      if grep -Eq '^HA Mode +active' <<< "$state"; then
        VAULT_SERVER=$server
        break
      fi
    done
  fi
  one_server "${VAULT_SERVER:-${servers%% *}}" "$@"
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
prepare_vault() {
  in_vault sh -ec '
    vault audit enable file file_path=stdout   # who used which key, values hashed
    vault auth enable approle
    vault secrets enable transit
    vault secrets enable database
    vault secrets enable -path=secret -version=2 kv
  ' > /dev/null
}
as_operator() { # name: from here on, the Vault is asked with the access of this person
  local password=${BINAS_OPERATOR_PASSWORD:-}
  [ -n "$password" ] || { read -rsp "password of $1: " password < /dev/tty; echo > /dev/tty; }
  VAULT_TOKEN=$(printf %s "$password" | in_vault vault write -field=token "auth/operators/login/$1" password=-)
  export VAULT_TOKEN
}
