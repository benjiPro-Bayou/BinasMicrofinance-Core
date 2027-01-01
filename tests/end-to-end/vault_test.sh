#!/usr/bin/env bash
# Proves on real containers what happens when the Vault is closed, comes back
# or is lost. Needs Docker and the images :one (make images).
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
export BINAS_HOME=$work/home BINAS_PORT=127.0.0.1:18090
compose() { docker compose --env-file "$BINAS_HOME/dev/env" -f "$root/deploy/docker/compose.yaml" "$@"; }
finish() {
  [ -e "$BINAS_HOME/dev/env" ] && compose --profile owner down -v > /dev/null 2>&1
  rm -rf "$work"
}
trap finish EXIT
fail() { echo "FAILED: $*" >&2; compose logs --tail 20 core-a core-worker >&2 || true; exit 1; }
sql() { compose exec -T database psql -v ON_ERROR_STOP=1 -At -U postgres core_sample -c "$1"; }
answers() { [ "$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 -H 'Host: localhost' "http://$BINAS_PORT/v1/system")" = 200 ]; }
healthy() { [ "$(docker inspect -f '{{.State.Health.Status}}' "binas-dev-$1-1")" = healthy ]; }
within() { # seconds, command
  local end=$((SECONDS + $1)); shift
  until "$@"; do [ $SECONDS -lt $end ] || return 1; sleep 0.5; done
}

"$root/deploy/environments/new-copy.sh" dev one > "$work/log" 2>&1 || { cat "$work/log"; fail "new copy"; }

echo "1. nobody has a lasting password, and the worker keeps the audit trail"
answers || fail "no answer"
[ "$(sql "SELECT count(*) FROM pg_roles WHERE rolcanlogin AND rolvaliduntil IS NULL AND rolname NOT IN ('postgres', 'core_sample_vault', 'message_sample_vault', 'partner_sample_vault', 'client_sample_vault')")" = 0 ] || fail "lasting login"
[ "$(sql "SELECT count(*) FROM pg_stat_activity WHERE datname = 'core_sample' AND usename LIKE 'v-approle-core-sam%'")" -gt 0 ] || fail "logins are not from the Vault"
[ ! -e "$BINAS_HOME/dev/vault/core_sample" ] && [ ! -e "$BINAS_HOME/dev/vault/message_sample" ] && [ ! -e "$BINAS_HOME/dev/vault/partner_sample" ] && [ ! -e "$BINAS_HOME/dev/vault/client_sample" ] || fail "the first password of the Vault is still there"
[ "$(sql "SELECT count(*) FROM platform.audit_check WHERE problems = '[]'")" = 1 ] || fail "the trail was not checked"
[ "$(sql "SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = relnamespace WHERE nspname IN ('platform', 'organisation') AND pg_get_userbyid(relowner) <> 'core_sample_owner'")" = 0 ] || fail "a table belongs to a login that will end"

echo "2. a new data key while the system works"
CORE_RELEASE=one compose run --rm -T owner new-key --institution sample > "$work/log" 2>&1 || { cat "$work/log"; fail "new key"; }
[ "$(sql "SELECT count(*) FROM platform.data_key WHERE purpose = 'seal'")" = 2 ] || fail "no new key"
answers || fail "no answer after the new key"

echo "3. the Vault stops: work goes on, a server that starts now waits for it"
"$root/deploy/vault/backup.sh" dev "$work/backup"
[ "$(stat -c %a "$work/backup")" = 600 ] || fail "others can read the backup"
compose restart vault > /dev/null 2>&1 # it comes back closed
for _ in $(seq 10); do answers || fail "a closed Vault stopped the system"; done
compose restart core-a > /dev/null 2>&1
sleep 6
healthy core-a && fail "a server started without its Vault"
for _ in $(seq 10); do answers || fail "one waiting server stopped the system"; done
"$root/deploy/vault/unseal.sh" dev
within 60 healthy core-a || fail "the server did not come back with the Vault"

echo "4. the Vault is lost and comes back from its backup"
compose rm -sf vault > /dev/null 2>&1
docker volume rm binas-dev_vault > /dev/null
compose up -d vault > /dev/null 2>&1
"$root/deploy/vault/restore.sh" dev "$work/backup"
"$root/deploy/vault/restore.sh" dev "$work/backup" 2> /dev/null && fail "a backup went over a Vault that is not empty"
compose restart core-b core-worker > /dev/null 2>&1
within 60 healthy core-b || fail "the data keys do not open with the Vault from the backup"
within 60 healthy core-worker || fail "the worker does not work with the Vault from the backup"
answers || fail "no answer after the restore"
echo "all four passed"
