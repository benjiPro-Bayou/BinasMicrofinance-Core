#!/usr/bin/env bash
# Makes a new, empty copy of the system for dev, test or training and starts it.
#   new-copy.sh <dev|test|training> <release> [host]
# Settings and passwords go to $BINAS_HOME/<copy>, never into the repository.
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
mkdir -p "$home"/{app,owner,database}

for who in app owner; do
  openssl rand -hex 24 > "$home/$who/database_password"
  cat > "$home/$who/institutions.json" <<JSON
[{"code": "sample", "hosts": ["$host"],
  "database": {"host": "database", "name": "core_sample", "user": "core_sample_$who",
               "password_file": "/run/settings/database_password", "tls": "disable"}}]
JSON
done
openssl rand -hex 24 > "$home/database/postgres_password"
# The program in the container is user 65532 and may only read. The folder
# above it stays closed for everybody else on this machine.
chmod 755 "$home"/{app,owner,database}
chmod 644 "$home"/*/*

cat > "$home/env" <<ENV
BINAS_PROJECT=binas-$copy
BINAS_ENVIRONMENT=$copy
BINAS_SETTINGS=$home
BINAS_PORT=${BINAS_PORT:-127.0.0.1:8080}
CORE_A_RELEASE=$release
CORE_B_RELEASE=$release
ENV

compose=(docker compose --env-file "$home/env" -f "$here/../docker/compose.yaml")
"${compose[@]}" up -d --wait database

# Two database users: the owner changes the tables, the program only uses them.
"${compose[@]}" exec -T database psql -v ON_ERROR_STOP=1 -q -U postgres <<SQL
CREATE ROLE binas_app NOLOGIN;
CREATE ROLE core_sample_owner LOGIN PASSWORD '$(cat "$home/owner/database_password")';
CREATE ROLE core_sample_app LOGIN PASSWORD '$(cat "$home/app/database_password")' IN ROLE binas_app;
CREATE DATABASE core_sample OWNER core_sample_owner;
REVOKE ALL ON DATABASE core_sample FROM PUBLIC;
GRANT CONNECT ON DATABASE core_sample TO core_sample_app;
SQL

export CORE_RELEASE=$release
"${compose[@]}" run --rm -T owner migrate
"${compose[@]}" run --rm -T owner install --institution sample \
  --business-date "$(TZ=Africa/Addis_Ababa date +%F)" --currency "ETB:2:half_up:Ethiopian birr"
"${compose[@]}" up -d --wait core-a core-b entry
echo "the $copy copy runs release $release on ${BINAS_PORT:-127.0.0.1:8080}"
