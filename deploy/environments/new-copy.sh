#!/usr/bin/env bash
# Makes a new, empty copy of the system for dev, test or training and starts it.
#   new-copy.sh <dev|test|training> <release> [host]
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
mkdir -p "$home"/{app,owner,database,vault,storage}

for who in app owner; do
  cat > "$home/$who/institutions.json" <<JSON
[{"code": "sample", "hosts": ["$host"],
  "database": {"host": "database", "name": "core_sample", "vault_role": "core-sample-$who", "tls": "disable"},
  "audit_storage": {"endpoint": "storage:9000", "bucket": "core-sample-audit", "secret": "core-sample/audit-storage",
                    "plain": true, "keep_days": 30}}]
JSON
done
openssl rand -hex 24 > "$home/database/postgres_password"
openssl rand -hex 24 > "$home/vault/database_admin"
printf 'ROOT_ACCESS_KEY=%s\nROOT_SECRET_KEY=%s\n' "$(openssl rand -hex 10)" "$(openssl rand -hex 20)" > "$home/storage/env"
# The program in the container is user 65532 and may only read. The folder
# above it stays closed for everybody else on this machine.
chmod 755 "$home"/{app,owner,database}
chmod 644 "$home"/{app,owner,database}/*

cat > "$home/env" <<ENV
BINAS_PROJECT=binas-$copy
BINAS_ENVIRONMENT=$copy
BINAS_SETTINGS=$home
BINAS_PORT=${BINAS_PORT:-127.0.0.1:8080}
CORE_A_RELEASE=$release
CORE_B_RELEASE=$release
CORE_WORKER_RELEASE=$release
OFFICE_PORTAL_A_RELEASE=$release
OFFICE_PORTAL_B_RELEASE=$release
ENV

compose=(docker compose --env-file "$home/env" -f "$here/../docker/compose.yaml")
"${compose[@]}" up -d --wait database
"${compose[@]}" up -d vault storage

# Nobody has a lasting login to the database of the institution. The Vault
# makes short ones for two groups: the owner changes the tables, the program
# only uses them.
"${compose[@]}" exec -T database psql -v ON_ERROR_STOP=1 -q -U postgres <<SQL
CREATE ROLE binas_app NOLOGIN;
CREATE ROLE core_sample_owner NOLOGIN;
CREATE ROLE vault_admin LOGIN CREATEROLE PASSWORD '$(cat "$home/vault/database_admin")';
GRANT binas_app, core_sample_owner TO vault_admin WITH ADMIN OPTION, INHERIT FALSE, SET FALSE;
CREATE DATABASE core_sample OWNER core_sample_owner;
REVOKE ALL ON DATABASE core_sample FROM PUBLIC;
GRANT CONNECT ON DATABASE core_sample TO binas_app, vault_admin;
SQL
"${compose[@]}" exec -T database psql -v ON_ERROR_STOP=1 -q -U postgres core_sample < "$here/../database/server-log.sql"

"$here/../vault/first-setup.sh" "$copy"
"$here/../vault/institution.sh" "$copy" sample
. "$here/../vault/common.sh" "$copy"
{ sed -n 's/^ROOT_ACCESS_KEY=//p; s/^ROOT_SECRET_KEY=//p' "$home/storage/env"; } |
  in_vault sh -ec 'read -r a; read -r s; vault kv put -mount=secret core-sample/audit-storage access_key="$a" secret_key="$s"' > /dev/null

export CORE_RELEASE=$release
"${compose[@]}" run --rm -T owner migrate
"${compose[@]}" run --rm -T owner install --institution sample --name "Sample Microfinance" \
  --business-date "$(TZ=Africa/Addis_Ababa date +%F)" < "$here/../start/ethiopia.json"
"${compose[@]}" run --rm -T core-worker make-storage --institution sample
"${compose[@]}" up -d --wait core-a core-b core-worker office-portal-a office-portal-b entry
echo "the $copy copy runs release $release on http://${BINAS_PORT:-127.0.0.1:8080}/office"
