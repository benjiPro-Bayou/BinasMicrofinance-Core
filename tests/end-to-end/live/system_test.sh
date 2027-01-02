#!/usr/bin/env bash
# The whole live system, with the files of deploy/live, on two sites made of containers:
#   - staff reach it only through the entry, and every connection is encrypted
#   - the reports read the copy of the database
#   - only the message and the partner program reach companies outside
#   - one machine with programs is lost and work goes on
#   - the monitoring notices a lost copy and a line with an alert, and tells people
#   - the practice switch of the whole system to the second site, timed (A11.7)
# It needs the images binas-database:test and :one of all programs (make test-live).
set -euo pipefail
. "$(dirname "$0")/common.sh"
show() { docker ps -a --format '{{.Names}} {{.Status}}' | grep -v "$prefix-[a-z-]*$" | grep -v "Up .*healthy" || true
  for m in app-a app-c; do for p in core worker entry; do docker logs --tail 4 "$prefix-$m-programs-$p-1" 2>&1 | cut -c1-300 || true; done; done; }

step "two sites, storages, deciders, databases"
prepare "$root/tests/end-to-end/live/plan.toml"
storages storage-a storage-b
backup_settings database-a database-b database-c
for m in database-a database-b small-a database-c; do part $m decider up -d > /dev/null 2>&1 & done
wait
part database-a database up -d > /dev/null 2>&1
within 60 is_role 1 primary || fail "no database"
part database-b database up -d > /dev/null 2>&1
part database-c database up -d > /dev/null 2>&1

step "Vault, institution, programs"
vaults > /dev/null 2>&1
institution
for what in audit:audit-storage files:file-storage; do
  { read -r a; read -r s; } < <(sed 's/^[a-z_]*=//' "$machines/storage-a/storage/given/${what%:*}")
  printf '{"access_key": "%s", "secret_key": "%s"}' "$a" "$s" | live look.sh kv put -mount=secret "core-sample/${what#*:}" - > /dev/null
done
second() { BINAS_NETWORK=container:$prefix-small-d BINAS_TEST_MACHINE=$prefix-small-d BINAS_MACHINE=$prefix-small-d "$root/deploy/vault/second-site.sh" "$machines/small-d" "$@"; }
cp -r "$machines/live/backup" "$machines/small-d/vault-backup/access"
programs() { local m=$1; shift; BINAS_ACCESS=$machines/$m/run part "$m" programs "$@"; }
access app-a
access app-b
programs app-a run --rm -T owner migrate > "$work/log" 2>&1 || { cat "$work/log"; fail "migrate"; }
programs app-a run --rm -T owner install --institution sample --name "Sample Microfinance" --business-date "$(TZ=Africa/Addis_Ababa date +%F)" \
  < "$root/deploy/start/ethiopia.json" > "$work/log" 2>&1 || { cat "$work/log"; fail "install"; }
programs app-a run --rm -T worker make-storage --institution sample > "$work/log" 2>&1 || { cat "$work/log"; fail "storage of the audit trail and of papers"; }
programs app-a run --rm -T message-owner migrate > "$work/log" 2>&1 || { cat "$work/log"; fail "migrate"; }
programs app-a run --rm -T message-owner install --institution sample > "$work/log" 2>&1 || { cat "$work/log"; fail "install"; }
for what in migrate "install --institution sample"; do
  programs app-a run --rm -T partner-owner $what > "$work/log" 2>&1 || { cat "$work/log"; fail "$what of the partner program"; }
  programs app-a run --rm -T client-owner $what > "$work/log" 2>&1 || { cat "$work/log"; fail "$what of the client program"; }
done
for m in app-a app-b; do programs $m up -d > /dev/null 2>&1 & done
wait

step "staff reach the entry, and everything is encrypted"
docker run -d --name "$prefix-staff" --network "$prefix" --ip 10.77.8.5 -v "$machines/live/authority.pem:/authority.pem:ro" "$tools" sleep infinity > /dev/null
staff() { docker exec -i "$prefix-staff" curl -s --max-time 5 --cacert /authority.pem --resolve "core.example.et:443:$(address "$1")" "https://core.example.et$2" "${@:3}"; }
answers() { [ "$(staff "$1" "$2" -o /dev/null -w '%{http_code}')" = 200 ]; }
within 90 answers app-a /v1/system || fail "the entry does not answer"
within 30 answers app-a /office/health || fail "the screens do not answer"
within 30 answers app-a /branch/health || fail "the screens of the branches do not answer"
within 30 answers app-b /v1/system || fail "the second entry does not answer"
docker exec "$prefix-staff" nc -z -w 2 "$(address app-a)" 8443 && fail "staff reach the core without the entry"
docker exec "$prefix-staff" nc -z -w 2 "$(address database-a)" 5432 && fail "staff reach the database"
healthy() { [ "$(docker inspect -f '{{.State.Health.Status}}' "$prefix-$1-programs-$2-1")" = healthy ]; }
for p in core worker message report partner client office-portal branch-portal online-portal entry; do within 40 healthy app-a $p || fail "$p on app-a is not healthy"; done
[ "$(sql 1 -c "SELECT count(*) FROM pg_stat_ssl s JOIN pg_stat_activity a USING (pid) WHERE client_addr IS NOT NULL AND NOT ssl")" = 0 ] || fail "a connection to the database is not encrypted"
[ "$(sql 1 -c "SELECT count(*) FROM pg_stat_activity WHERE usename LIKE 'v-approle-core%' AND client_addr IS NOT NULL")" -gt 0 ] || fail "the core does not use logins of the Vault"

step "the app of a client reaches its own door and nothing else"
docker run -d --name "$prefix-client" --network "$prefix" --ip 10.77.7.5 -v "$machines/live/authority.pem:/authority.pem:ro" "$tools" sleep infinity > /dev/null
client() { docker exec "$prefix-client" curl -s --max-time 5 --cacert /authority.pem --resolve "app.example.et:8441:$(address app-a)" "https://app.example.et:8441$1"; }
started() { client /app/v1/start | grep -q '"institution":"sample"'; }
within 30 started || fail "the app does not reach the client program"
client /online/health > /dev/null && client /online | grep -q "<html" || fail "online banking does not open"
client /v1/system | grep -q release && fail "the app reaches the core"
docker exec "$prefix-client" nc -z -w 2 "$(address app-a)" 443 && fail "clients reach the door of the staff"

step "the app of a loan officer reaches only its own part of the core"
field() { docker exec "$prefix-client" curl -s -o /dev/null -w '%{http_code}' --max-time 5 --cacert /authority.pem --resolve "field.example.et:8442:$(address app-a)" "https://field.example.et:8442$1"; }
[ "$(field /field/v1/field-own)" = 401 ] || fail "the field app does not reach the core"
for place in /v1/system /app/v1/start /office /field/v1/health/ready; do case "$(field $place)" in 403|404) ;; *) fail "the field app reaches $place";; esac; done

step "reports read the copy"
readers() { sql "$1" -c "SELECT count(*) FROM pg_stat_activity WHERE datname = 'core_sample' AND usename LIKE 'v-approle-report%'"; }
from_copy() { [ "$(readers 2)" -gt 0 ]; }
within 30 from_copy || fail "the report program does not use the copy"

step "only the message and the partner program reach the outside"
outside() { docker run --rm --user "$1" --network "container:$prefix-app-a" "$tools" nc -z -w 2 10.77.9.2 443; }
docker exec -d "$prefix-admin" nc -lk -p 443
sleep 1
outside 65533 || fail "the message program does not reach a company outside"
outside 65531 || fail "the partner program does not reach a partner"
outside 65532 2> /dev/null && fail "the core reaches the outside"

step "a machine with programs is lost"
programs app-a kill > /dev/null 2>&1
for _ in $(seq 10); do answers app-b /v1/system || fail "the lost machine stopped the other one"; done
programs app-a up -d > /dev/null 2>&1

step "the monitoring tells people"
# It takes everything that comes and never answers, so it hears an alert more than once.
docker exec -d "$prefix-admin" socat -u TCP-LISTEN:9000,fork,reuseaddr OPEN:/tmp/told,creat,append
told() { docker exec "$prefix-admin" grep -q "$1" /tmp/told 2> /dev/null; }
for m in small-c small-d; do part $m monitor up -d > /dev/null 2>&1; done
for m in app-a database-a database-b database-c small-c; do part $m watch up -d > /dev/null 2>&1 & done
wait
ask() { docker exec "$prefix-small-c" curl -s --cacert /machine/monitor/authority.pem --cert /machine/monitor/server.pem --key /machine/monitor/server.key https://monitor-1.binas.internal:9090/api/v1/query --data-urlencode "query=$1"; }
seen() { grep -q '"value"' <<< "$(ask "$1")"; }
within 60 seen 'binas_database_in_charge == 1' || fail "the monitoring does not see the database in charge"
within 30 seen 'binas_database_copies_here == 1' || fail "the monitoring does not see the copy"
within 30 seen 'binas_part_answers{part="core"} == 1' || fail "the monitoring does not see the core"
within 30 seen 'up{job="vaults"} == 1' || fail "the monitoring does not see the Vault"
within 30 seen 'up{job="other_monitoring"} == 1' || fail "the two monitorings do not see each other"
within 60 seen 'binas_backup_last_seconds > 0' || fail "the monitoring does not see the backups"
wrong='ALERTS{alertname=~"CopyLost|VaultClosed|ProgramDown|SecondSiteBehind", alertstate="firing"}'
seen "$wrong" && fail "an alert without a reason: $(ask "$wrong")"
docker kill database-2.binas.internal > /dev/null
within 200 told CopyLost || fail "nobody was told that the copy is lost"
docker start database-2.binas.internal > /dev/null
within 20 docker exec "$prefix-small-c-monitor-all-logs-1" sh -c 'ls /logs/*/small-c-vault.log.gz' > /dev/null || fail "the records of the Vault are not kept"

step "practice switch of the whole system"
second backup
sql 1 core_sample -c "CREATE TABLE last_one AS SELECT clock_timestamp() AS at"
start=$SECONDS
for m in app-a app-b; do programs $m stop > /dev/null 2>&1 & done
wait
db 3 switch.py planned <<< site-2
second restore > "$work/log" 2>&1 || { cat "$work/log"; fail "the Vault of the second site"; }
sleep 2
for who in samuel tigist hana; do
  base64 -d "$machines/live/parts/$who.part" | gpg --homedir "$work/people/$who" --batch --quiet --decrypt 2> /dev/null |
    BINAS_VAULT_SERVERS=https://vault-4.binas.internal:8200 live unseal.sh
done
export BINAS_VAULT_SERVERS=https://vault-4.binas.internal:8200
within 30 access app-c || fail "no access for the second site"
programs app-c up -d > /dev/null 2>&1 &
# The audit trail now goes to the storage of the first site, photos and papers to both.
programs app-c run --rm -T worker make-storage --institution sample > "$work/log" 2>&1 || { cat "$work/log"; fail "the storages of the second site"; }
wait $!
within 120 answers app-c /v1/system || fail "the second site does not answer"
within 60 answers app-c /office/health || fail "the screens of the second site do not answer"
within 60 answers app-c /branch/health || fail "the branch screens of the second site do not answer"
took=$((SECONDS - start))
echo "         the second site answers staff after $took seconds; allowed are 14400"
[ $took -lt 14400 ] || fail "too slow"
[ "$(sql 3 core_sample -c "SELECT count(*) FROM last_one")" = 1 ] || fail "the last change is missing"
for p in worker message report partner client; do within 60 healthy app-c $p || fail "$p on the second site is not healthy"; done
step "all good"
