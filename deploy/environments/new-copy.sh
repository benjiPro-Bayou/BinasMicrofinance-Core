#!/usr/bin/env bash
# Makes a new, empty copy of the system for dev, test or training and starts it.
#   new-copy.sh <dev|test|training> <release> [host]
# With BINAS_TEST_SENDER=on nobody needs an SMS company: the code of a sign in
# is in the answer of the server, for a tester. Never use it with real people.
# Settings and access go to $BINAS_HOME/<copy>, never into the repository. The
# programs get their passwords from the Vault.
set -euo pipefail

copy=${1:?which copy: dev, test or training}
release=${2:?which release}
host=${3:-localhost}
case $copy in
  dev | test | training) ;;
  *) echo "only dev, test and training can be made with this script" >&2; exit 1 ;;
esac

here=$(cd "$(dirname "$0")" && pwd)
home=${BINAS_HOME:-$HOME/.binas}/$copy
if [ -e "$home" ]; then
  echo "$home exists already" >&2
  exit 1
fi
umask 077
mkdir -p "$home"/{core-app,core-owner,message-app,message-owner,report-app,database,vault,storage}

for who in app owner; do
  cat > "$home/core-$who/institutions.json" <<JSON
[{"code": "sample", "hosts": ["$host"],
  "database": {"host": "database", "name": "core_sample", "vault_role": "core-sample-$who", "tls": "disable"},
  "audit_storage": {"endpoint": "storage:9000", "bucket": "core-sample-audit", "secret": "core-sample/audit-storage",
                    "plain": true, "keep_days": 30}}]
JSON
  cat > "$home/message-$who/institutions.json" <<JSON
[{"code": "sample",
  "database": {"host": "database", "name": "message_sample", "vault_role": "message-sample-$who", "tls": "disable"}}]
JSON
done
# The report program reads the database of the core, with a login of its own.
cat > "$home/report-app/institutions.json" <<JSON
[{"code": "sample",
  "database": {"host": "database", "name": "core_sample", "vault_role": "report-sample-app", "tls": "disable"}}]
JSON
openssl rand -hex 24 > "$home/database/postgres_password"
for database in core_sample message_sample; do openssl rand -hex 24 > "$home/vault/$database"; done
printf 'ROOT_ACCESS_KEY=%s\nROOT_SECRET_KEY=%s\n' "$(openssl rand -hex 10)" "$(openssl rand -hex 20)" > "$home/storage/env"
# The program in the container is user 65532 and may only read. The folder
# above it stays closed for everybody else on this machine.
chmod 755 "$home"/{core-app,core-owner,message-app,message-owner,report-app,database}
chmod 644 "$home"/{core-app,core-owner,message-app,message-owner,report-app,database}/*

cat > "$home/env" <<ENV
BINAS_PROJECT=binas-$copy
BINAS_ENVIRONMENT=$copy
BINAS_SETTINGS=$home
BINAS_PORT=${BINAS_PORT:-127.0.0.1:8080}
CORE_A_RELEASE=$release
CORE_B_RELEASE=$release
CORE_WORKER_RELEASE=$release
MESSAGE_A_RELEASE=$release
MESSAGE_B_RELEASE=$release
REPORT_A_RELEASE=$release
REPORT_B_RELEASE=$release
BINAS_TEST_SENDER=${BINAS_TEST_SENDER:-off}
BINAS_OPEN_FILES=${BINAS_OPEN_FILES:-100000}
OFFICE_PORTAL_A_RELEASE=$release
OFFICE_PORTAL_B_RELEASE=$release
ENV

compose=(docker compose --env-file "$home/env" -f "$here/../docker/compose.yaml")
"${compose[@]}" up -d --wait database
"${compose[@]}" up -d vault storage

# Nobody has a lasting login to the database of the institution. The Vault
# makes short ones for the groups: the owner changes the tables, the program
# only uses them, and binas_report reads a few views for the reports.
{
  echo "CREATE ROLE binas_app NOLOGIN; CREATE ROLE binas_report NOLOGIN;"
  for database in core_sample message_sample; do
    # Every program has the group binas_app in its own database. Only the group
    # <database>_app may connect there, so no program reaches the database of
    # another one.
    cat <<SQL
CREATE ROLE ${database}_app NOLOGIN;
CREATE ROLE ${database}_owner NOLOGIN;
CREATE ROLE ${database}_vault LOGIN CREATEROLE PASSWORD '$(cat "$home/vault/$database")';
GRANT binas_app, binas_report, ${database}_app, ${database}_owner TO ${database}_vault WITH ADMIN OPTION, INHERIT FALSE, SET FALSE;
CREATE DATABASE $database OWNER ${database}_owner;
REVOKE ALL ON DATABASE $database FROM PUBLIC;
GRANT CONNECT ON DATABASE $database TO ${database}_app, ${database}_vault;
SQL
  done
} | "${compose[@]}" exec -T database psql -v ON_ERROR_STOP=1 -q -U postgres
"${compose[@]}" exec -T database psql -v ON_ERROR_STOP=1 -q -U postgres core_sample < "$here/../database/server-log.sql"

"$here/../vault/first-setup.sh" "$copy"
"$here/../vault/institution.sh" "$copy" sample core
"$here/../vault/institution.sh" "$copy" sample message
"$here/../vault/institution.sh" "$copy" sample report
. "$here/../vault/common.sh" "$copy"
{ sed -n 's/^ROOT_ACCESS_KEY=//p; s/^ROOT_SECRET_KEY=//p' "$home/storage/env"; } |
  in_vault sh -ec 'read -r a; read -r s; vault kv put -mount=secret core-sample/audit-storage access_key="$a" secret_key="$s"' > /dev/null

export CORE_RELEASE=$release
"${compose[@]}" run --rm -T owner migrate
"${compose[@]}" run --rm -T owner install --institution sample --name "Sample Microfinance" \
  --business-date "$(TZ=Africa/Addis_Ababa date +%F)" < "$here/../start/ethiopia.json"
"${compose[@]}" run --rm -T core-worker make-storage --institution sample
export MESSAGE_RELEASE=$release
"${compose[@]}" run --rm -T message-owner migrate
"${compose[@]}" run --rm -T message-owner install --institution sample
"${compose[@]}" up -d --wait core-a core-b core-worker message-a message-b report-a report-b office-portal-a office-portal-b entry
# The first two administrators choose their passwords with these codes, which
# end after one day. This command gives a new one until then. They are samples:
# their phone numbers belong to nobody.
echo
for person in "abel.desta Abel Desta +251900000001" "hana.tesfaye Hana Tesfaye +251900000002"; do
  read -r user first last phone <<< "$person"
  "${compose[@]}" run --rm -T core-worker add-administrator --institution sample --username "$user" \
    --first-name "$first" --last-name "$last" --phone "$phone" $([ "${BINAS_TEST_SENDER:-off}" = on ] || echo --authenticator)
done
echo "the $copy copy runs release $release on http://${BINAS_PORT:-127.0.0.1:8080}/office"
