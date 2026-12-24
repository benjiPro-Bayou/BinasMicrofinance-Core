#!/usr/bin/env bash
# Proves the live setup of the Vault, with the files of deploy/live and
# deploy/vault on machines made of containers:
#   - five people hold the key, three open it, and nobody stays administrator
#   - it makes logins at the database in charge, over an encrypted connection
#   - an access works only from the machine that it was made for
#   - one of the three servers is lost and work goes on
#   - three people make a new administrator together
#   - the second site opens the backup
# It needs the image binas-database:test (make database-image).
set -euo pipefail
. "$(dirname "$0")/common.sh"
show() { for n in 1 2 3 4; do docker logs --tail 8 "vault-$n.binas.internal" 2>&1 | cut -c1-400 || true; done; }

step "the machines and a database start"
prepare "$root/tests/end-to-end/live/plan.toml"
storages storage-a storage-b
backup_settings database-a database-b
for m in database-a database-b small-a; do part $m decider up -d > /dev/null 2>&1 & done
wait
part database-a database up -d > /dev/null 2>&1

step "five people hold the key of three Vaults"
vaults
[ "$(cat "$machines"/live/parts/*.part | sort -u | wc -l)" = 5 ] || fail "there are not five different parts"
grep -h . "$machines"/live/parts/*.part | base64 -d | grep -aqE '^[0-9a-f]{66}$' && fail "a part can be read by everybody"
within 60 is_role 1 primary || fail "no database"
institution

step "logins for the programs, each only from its own machine"
access app-a
access app-b
# asks <machine> <access of which machine> <what>
login() { # from which machine, whose access, which server
  docker run --rm --network "container:$prefix-$1" -v "$machines/$2/run/core-app:/run/access:ro" -v "$machines/live/authority.pem:/authority.pem:ro" -e VAULT_CACERT=/authority.pem \
    -e "VAULT_ADDR=https://vault-${3:-1}.binas.internal:8200" --entrypoint "" hashicorp/vault:2.2.3 \
    sh -ec 'VAULT_TOKEN=$(vault write -field=token auth/approle/login role_id=@/run/access/vault_role secret_id=@/run/access/vault_secret); export VAULT_TOKEN; vault read -format=json database/creds/core-sample-app; vault read secret/data/other 2>&1 || true'
}
login app-a app-a > "$work/login" || fail "no login for app-a"
grep -q '"username"' "$work/login" || fail "no login for app-a"
grep -q 'permission denied' "$work/login" || fail "it reads what belongs to others"
user=$(python3 -c 'import json, sys; d = json.JSONDecoder().raw_decode(open(sys.argv[1]).read())[0]["data"]; print(d["username"], d["password"])' "$work/login")
enter() { docker run --rm --network "container:$prefix-app-a" -v "$machines/live/authority.pem:/authority.pem:ro" -e "PGPASSWORD=${user#* }" postgres:19 \
  psql "host=database-1.binas.internal user=${user% *} dbname=$1 sslmode=verify-full sslrootcert=/authority.pem" -Atc "SELECT ssl FROM pg_stat_ssl WHERE pid = pg_backend_pid()" 2> /dev/null; }
[ "$(enter core_sample)" = t ] || fail "the login does not work"
enter message_sample > /dev/null && fail "the core reaches the database of the messages"
login app-b app-a > /dev/null 2>&1 && fail "the access of app-a works on app-b"
docker exec "$prefix-small-b" true
login app-c app-a > /dev/null 2>&1 && fail "the second site reaches the Vault of the first one"

step "the setup ends: nobody is administrator"
old=$(cat "$machines/live/vault/administrator")
live live.sh operator worku > "$work/operator"
live live.sh end
[ ! -e "$machines/live/vault/administrator" ] || fail "the access of the administrator is still there"
VAULT_TOKEN=$old live look.sh token lookup > /dev/null 2>&1 && fail "the old access of the administrator works"
password=$(cut -d' ' -f2 "$work/operator")
BINAS_OPERATOR_PASSWORD=$password live access.sh app-a worku | tar -xC "$machines/app-a/run" || fail "an operator cannot give a machine its access"
login app-a app-a > /dev/null || fail "the new access does not work"
as_operator=$(live look.sh write -field=token auth/operators/login/worku password="$password")
VAULT_TOKEN=$as_operator live look.sh read database/creds/core-sample-app > /dev/null 2>&1 && fail "an operator gets a login to the database"
VAULT_TOKEN=$as_operator live look.sh read secret/data/core-sample/audit-storage > /dev/null 2>&1 && fail "an operator reads a secret"

step "one of three servers is lost"
docker kill vault-1.binas.internal > /dev/null
again() { login app-a app-a "$1" > /dev/null 2>&1; }
within 60 again 2 || fail "no logins without the first server"
docker start vault-1.binas.internal > /dev/null
sleep 3
is_open 1 && fail "a restarted server is open without the people"
open_vaults tigist samuel
sleep 1
is_open 1 && fail "two people open the Vault"
open_vaults abel
within 20 is_open 1 || fail "three people do not open it"

step "three people make a new administrator"
export BINAS_OPERATOR_PASSWORD=$password
live live.sh administrator start nobody > /dev/null 2>&1 && fail "somebody unknown starts it"
nonce=$(live live.sh administrator start worku | sed 's/.*: //')
gives hana live.sh administrator part worku "$nonce"
gives meron live.sh administrator part worku "$nonce"
made=$(gives tigist live.sh administrator part worku "$nonce")
live live.sh administrator take worku "$made"
grep -qx operator <<< "$(live look.sh policy list)" || fail "the new administrator may do nothing"

step "the second site opens the backup"
mkdir -p "$machines/small-d/vault-backup"
cp -r "$machines/live/backup" "$machines/small-d/vault-backup/access"
second() { BINAS_NETWORK=container:$prefix-small-d BINAS_TEST_MACHINE=$prefix-small-d BINAS_MACHINE=$prefix-small-d "$root/deploy/vault/second-site.sh" "$machines/small-d" "$@"; }
second backup
live look.sh kv put -mount=secret core-sample/after x=1 > /dev/null
second backup
live live.sh end
second restore
sleep 3
for who in hana meron tigist; do
  base64 -d "$machines/live/parts/$who.part" | gpg --homedir "$work/people/$who" --batch --quiet --decrypt 2> /dev/null |
    BINAS_VAULT_SERVERS=https://vault-4.binas.internal:8200 live unseal.sh
done
within 30 is_open 4 || fail "the second site does not open the backup"
leads() { docker exec -e VAULT_CACERT=/run/settings/authority.pem -e VAULT_ADDR=https://vault-4.binas.internal:8200 vault-4.binas.internal vault status | grep -Eq '^HA Mode +active'; }
within 20 leads || fail "the Vault of the second site does not work"
BINAS_VAULT_SERVERS=https://vault-4.binas.internal:8200 access app-c || fail "no access for a machine of the second site"
step "all good"
