#!/usr/bin/env bash
# Proves the copies, the backups and the change of site of the database (A11.7),
# with the files of deploy/live on two sites made of containers:
#   - the machine of the database in charge is lost: the copy takes over and no confirmed payment is lost
#   - a backup on both storages, back at a chosen minute, and nobody with the key of a database can destroy it
#   - the practice switch to the second site and back, timed
#   - the whole system goes back to a chosen minute
#   - the connection is cut and a person starts the second site; the first one stops when it sees that, and follows
# It needs the image binas-database:test (make database-image).
set -euo pipefail
. "$(dirname "$0")/common.sh"

of_site_1() { is_role 1 "$1" && echo 1 || { is_role 2 "$1" && echo 2; }; }
db_of_site_1() { of_site_1 primary; }
show() { for n in 1 3; do db $n patronictl list || true; done; docker logs --tail 15 database-1.binas.internal; docker logs --tail 15 database-3.binas.internal; }

# A client that pays without a pause, and notes each payment that was confirmed.
writer() { # on which machine
  # shellcheck disable=SC2016 # the shell of the container uses them
  docker run -d --name "$prefix-writer" --network "container:$prefix-$1" -v "$machines/live/authority.pem:/authority.pem:ro" -e PGPASSWORD=sample -e PGCONNECT_TIMEOUT=2 \
    -e PGHOST=database-1.binas.internal,database-2.binas.internal,database-3.binas.internal -e PGUSER=writer -e PGDATABASE=postgres \
    -e PGTARGETSESSIONATTRS=read-write -e PGSSLMODE=verify-full -e PGSSLROOTCERT=/authority.pem -e PGOPTIONS='-c statement_timeout=5s' postgres:19 \
    bash -c 'while :; do n=$(psql -AtqXc "INSERT INTO payment DEFAULT VALUES RETURNING number" 2> /dev/null) && echo "$(date +%s) $n"; sleep 0.02; done' > /dev/null
}
paid() { docker logs --tail 1 "$prefix-writer" 2> /dev/null | cut -d' ' -f2; }
goes_on() { # a try takes up to five seconds when it asks lost servers first
  local before n; before=$(paid)
  for n in $(seq 12); do sleep 0.5; [ "$(paid)" = "$before" ] || return 0; done; return 1
}
lost() { # confirmed payments that a server does not have
  docker logs "$prefix-writer" 2> /dev/null | sort -k2 > "$work/confirmed"
  sql "$1" -c "SELECT number FROM payment" | sort > "$work/there"
  join -v 1 -1 2 -2 1 "$work/confirmed" "$work/there"
}
longest_pause() { docker logs "$prefix-writer" 2> /dev/null | awk '{ if (last && $1 - last > most) most = $1 - last; last = $1 } END { print most + 0 }'; }
new_writer() { docker rm -f "$prefix-writer" > /dev/null; writer app-c; within 30 goes_on || fail "no payments"; }

step "two sites start"
prepare "$root/tests/end-to-end/live/plan.toml"
storages storage-a storage-b
backup_settings database-a database-b database-c
for m in database-a database-b small-a database-c; do part $m decider up -d > /dev/null 2>&1 & done
wait
for m in database-a database-b; do part $m database up -d > /dev/null 2>&1; done
within 60 db_of_site_1 > /dev/null || fail "no server of site 1 is in charge"
part database-c database up -d > /dev/null 2>&1
with_copy() { [ "$(sql "$1" -c "SELECT count(*) FROM pg_stat_replication WHERE sync_state = 'sync'")" = 1 ]; }
first=$(db_of_site_1)
within 60 with_copy "$first" || fail "there is no copy on the same site"
within 60 is_role 3 standby_leader || fail "the second site does not follow"
sql "$first" -c "CREATE ROLE writer LOGIN PASSWORD 'sample'" -c "CREATE TABLE payment (number bigserial PRIMARY KEY, at timestamptz NOT NULL DEFAULT clock_timestamp())" \
  -c "GRANT ALL ON payment, payment_number_seq TO writer"

step "only our own servers get in, and only with encryption"
from() { docker exec -i "$prefix-$1" "${@:2}"; }
from database-b curl -s -o /dev/null --max-time 3 http://10.77.1.21:8008/ && fail "Patroni answers without encryption"
from app-a nc -z -w 2 10.77.1.21 5432 || fail "the programs do not reach the database"
from app-a nc -z -w 2 10.77.1.31 2379 && fail "the programs reach the decider"
from app-c nc -z -w 2 10.77.1.21 5432 && fail "the programs of the second site reach the database of the first one"
docker run --rm --network "container:$prefix-app-a" -e PGPASSWORD=sample postgres:19 psql "host=10.77.1.21 user=writer dbname=postgres sslmode=disable" -c "SELECT 1" > /dev/null 2>&1 && fail "the database answers without encryption"
docker run --rm --network "container:$prefix-app-a" postgres:19 psql "host=10.77.1.21 user=postgres dbname=postgres" -c "SELECT 1" > /dev/null 2>&1 && fail "the owner of everything gets in over the network"
code=$(docker exec -i "$prefix-database-a" curl -sk -o /dev/null -w '%{http_code}' --max-time 3 -X PATCH -d '{"ttl": 20}' https://10.77.1.22:8008/config)
[ "$code" = 403 ] || fail "somebody without a certificate changes the settings: $code"

step "backups on both storages, back at a chosen minute"
has_backups() { [ "$(db "$first" pgbackrest --stanza=binas --output=json info | python3 -c 'import json, sys; print(len({b["database"]["repo-key"] for s in json.load(sys.stdin) for b in s["backup"]}))')" = 2 ]; }
within 90 has_backups || fail "there are no backups on both storages"
sql "$first" -c "CREATE TABLE before_mistake AS SELECT generate_series(1, 1000) AS n"
moment=$(sql "$first" -c "SELECT clock_timestamp()")
sleep 1
sql "$first" -c "DELETE FROM before_mistake" -c "SELECT pg_switch_wal()" > /dev/null
restored() { docker exec "$prefix-restored" psql -h /run/postgresql -U postgres -AtXc "$1" 2> /dev/null; }
BINAS_NETWORK=container:$prefix-database-c "$root/deploy/live/restore.sh" "$machines/database-c" "$moment" "$prefix-restored" > /dev/null
ready() { [ "$(restored "SELECT NOT pg_is_in_recovery()")" = t ]; }
within 60 ready || { docker logs "$prefix-restored" >&2; fail "the backup does not come back"; }
[ "$(restored "SELECT count(*) FROM before_mistake")" = 1000 ] || fail "the restored database is not that of the chosen minute"
docker rm -fv "$prefix-restored" > /dev/null
docker volume rm "$prefix-restored" > /dev/null
# Somebody who holds a database server removes all backups. The versions stay.
s3() { # method, path: with the key of the databases
  local key
  key=$(python3 -c 'import json, sys; s = json.load(open(sys.argv[1]))["storages"][1]; print(s["access_key"] + ":" + s["secret_key"])' "$work/backup.json")
  from database-c curl -sk --aws-sigv4 aws:amz:us-east-1:s3 --user "$key" -X "$1" "https://storage-2.binas.internal:9000/$2" -w '%{http_code}'
}
version=$(s3 GET 'database-backup?versions&prefix=binas/backup/binas/backup.info' | grep -o '<VersionId>[^<]*' | head -1 | cut -d'>' -f2)
[ -n "$version" ] || fail "the storage keeps no versions"
[[ $(s3 DELETE "database-backup/binas/backup/binas/backup.info?versionId=$version") == *403 ]] || fail "the key of the databases destroys a version of a backup"

step "the machine of the database in charge is lost"
second=$((3 - first))
letter=$([ "$first" = 1 ] && echo a || echo b)
writer app-a
within 30 goes_on || fail "no payments"
docker kill "database-$first.binas.internal" "decider-$first.binas.internal" > /dev/null
within 90 is_role $second primary || fail "the copy did not take over"
within 30 goes_on || fail "no payments after the copy took over"
[ -z "$(lost $second)" ] || fail "confirmed payments are lost: $(lost $second)"
echo "         the copy took over; payments paused for $(longest_pause) seconds, and none of $(wc -l < "$work/confirmed") was lost"
part "database-$letter" decider up -d > /dev/null 2>&1
part "database-$letter" database up -d > /dev/null 2>&1
within 90 with_copy $second || fail "the lost server did not come back as a copy"

step "practice: the second site takes over, and gives back"
docker rm -f "$prefix-writer" > /dev/null
writer app-c # it reaches only the servers of its own site
follows() { [ "$(sql "$1" -c "SELECT count(*) FROM pg_stat_wal_receiver WHERE status = 'streaming'")" = 1 ]; }
within 60 follows 3 || fail "the second site is not connected"
sql $second -c "INSERT INTO payment DEFAULT VALUES" -c "CREATE TABLE last_one AS SELECT max(number) AS number FROM payment"
db 3 switch.py planned <<< no > /dev/null 2>&1 && fail "it changed the site without a yes"
is_role 3 standby_leader || fail "it changed the site without a yes"
start=$SECONDS
db 3 switch.py planned <<< site-2 || fail "practice switch"
within 30 goes_on || fail "no payments on the second site"
echo "         the second site took payments after $((SECONDS - start)) seconds; allowed are 14400"
[ $((SECONDS - start)) -lt 14400 ] || fail "too slow"
[ "$(sql 3 -c "SELECT count(*) FROM payment JOIN last_one USING (number)")" = 1 ] || fail "the last payment before the change is missing"
within 60 of_site_1 standby_leader > /dev/null || fail "the first site does not follow"
leads=$(of_site_1 standby_leader)
within 30 follows "$leads" || fail "the first site is not connected"
db "$leads" switch.py planned <<< site-1 || fail "switch back"
within 30 is_role 3 standby_leader || fail "the second site does not follow again"
[ -z "$(lost "$(db_of_site_1)")" ] || fail "payments of the second site are lost"

step "the connection between the sites is cut"
first=$(db_of_site_1)
sql "$first" -c "CREATE TABLE arrived AS SELECT 1 AS n"
arrived() { [ "$(sql 3 -c "SELECT count(*) FROM pg_class WHERE relname = 'arrived'")" = 1 ]; }
within 60 arrived || fail "the second site is behind"
db 3 switch.py emergency <<< site-2 > /dev/null 2>&1 && fail "an emergency although the first site answers"
for m in app-c database-c small-d storage-b; do
  from $m nft 'insert rule inet binas input ip saddr 10.77.1.0/24 drop; insert rule inet binas output ip daddr 10.77.1.0/24 drop'
done
sleep 1
sql "$first" -c "CREATE TABLE only_on_site_1 AS SELECT clock_timestamp() AS at" # a payment that does not arrive
start=$SECONDS
db 3 switch.py emergency <<< site-2 || fail "emergency"
new_writer
echo "         the second site took payments after $((SECONDS - start)) seconds"
is_role "$first" primary || fail "the first site should still believe that it is in charge"
for m in app-c database-c small-d storage-b; do from $m nft -f /machine/firewall.nft; done
stopped() { ! is_role "$1" primary && ! is_role "$1" replica; }
within 60 stopped "$first" || fail "two sites take payments"
grep -q '"alert": "other_site_in_charge"' <<< "$(docker logs "database-$first.binas.internal" 2>&1)" || fail "no alert that the first site stopped"
for _ in $(seq 24); do db_of_site_1 > /dev/null && fail "the copy of the first site took over"; sleep 0.5; done
for n in 1 2; do docker restart -t 5 "database-$n.binas.internal" > /dev/null & done
wait
sleep 8
db_of_site_1 > /dev/null && fail "the first site takes payments after a restart"
goes_on || fail "the second site stopped"

step "the first site follows again"
for n in "$first" $((3 - first)); do
  db "$n" switch.py join <<< "database-$n.binas.internal" || fail "join"
  within 90 follows "$n" || fail "database-$n does not follow"
done
[ "$(sql "$first" -c "SELECT count(*) FROM pg_class WHERE relname = 'only_on_site_1'")" = 0 ] || fail "the old data are still in use"
db "$first" test -e /var/lib/postgresql/lost-4/PG_VERSION || fail "the payments that did not arrive were not kept"
db 3 switch.py storage all
leads=$(of_site_1 standby_leader)
db "$leads" switch.py planned <<< site-1 || fail "switch back after the emergency"
within 60 with_copy "$leads" || fail "no copy on the same site after the emergency"
[ -z "$(lost "$leads")" ] || fail "payments of the second site are lost"

step "the whole system goes back to a chosen minute"
has_new_backups() { first=$leads; has_backups; }
within 120 has_new_backups || fail "no backup after the emergency"
sql "$leads" -c "CREATE TABLE wrong AS SELECT 1 AS n" -c "SELECT pg_switch_wal()" > /dev/null
moment=$(sql "$leads" -c "SELECT clock_timestamp()")
sleep 2
sql "$leads" -c "DROP TABLE wrong" -c "SELECT pg_switch_wal()" > /dev/null
saved() { [ "$(sql "$leads" -c "SELECT count(*) FROM pg_ls_archive_statusdir() WHERE name LIKE '%.ready'")" = 0 ]; }
within 60 saved || fail "the changes are not in the backups"
docker rm -f "$prefix-writer" > /dev/null
db "$leads" switch.py show > "$work/shown"
grep -q "backups in binas-" "$work/shown" || fail "the backups did not start again after the emergency"
for m in database-a database-b database-c; do part $m database down -v > /dev/null 2>&1 & done
wait
for m in database-a database-b small-a database-c; do part $m decider down -v > /dev/null 2>&1 & done
wait
for m in database-a database-b small-a database-c; do part $m decider up -d > /dev/null 2>&1 & done
wait
backups=$(sed -n 's/.*backups in \(binas[0-9-]*\).*/\1/p' "$work/shown" | tail -1)
cp "$machines/database-a/env" "$work/env"
printf 'BINAS_RESTORE_TO="%s"\nBINAS_SWITCH_NUMBER="10"\nBINAS_BACKUPS="%s"\n' "$moment" "$backups" >> "$machines/database-a/env"
part database-a database up -d > /dev/null 2>&1
within 120 is_role 1 primary || fail "the system does not come back from the backup"
[ "$(sql 1 -c "SELECT count(*) FROM pg_class WHERE relname = 'wrong'")" = 1 ] || fail "it is not the chosen minute"
cp "$work/env" "$machines/database-a/env"
for m in database-a database-b database-c; do part $m database up -d > /dev/null 2>&1; done
within 60 is_role 1 primary || fail "it does not start again without the two lines"
within 90 with_copy 1 || fail "no copy after the restore"
within 60 follows 3 || fail "the second site does not follow after the restore"
step "all good"
