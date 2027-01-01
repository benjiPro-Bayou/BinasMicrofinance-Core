#!/usr/bin/env bash
# Prints what a new database server needs for one institution: the databases of
# the core, of the message, the partner and the client program, and the groups that use them.
#   institution.sh <folder "vault" of the copy> <institution>
# It makes a first password for the Vault in that folder. The Vault changes it
# at once (deploy/vault/institution.sh), so it is worth nothing after that. In live:
#   institution.sh live/vault sample | ssh <machine of the database in charge> \
#     sudo docker exec -i database-1.<domain> psql -v ON_ERROR_STOP=1 -q -U postgres postgres
set -euo pipefail
passwords=${1:?which folder}
institution=${2:?which institution}
[[ $institution =~ ^[a-z][a-z0-9]*$ ]] || { echo "the code of an institution has small letters and digits only" >&2; exit 1; }
umask 077
mkdir -p "$passwords"
# Nobody has a lasting login to the database of the institution. The Vault
# makes short ones for the groups: the owner changes the tables, the program
# only uses them, and binas_report reads a few views for the reports.
echo "CREATE ROLE binas_app NOLOGIN; CREATE ROLE binas_report NOLOGIN;"
for database in "core_$institution" "message_$institution" "partner_$institution" "client_$institution"; do
  openssl rand -hex 24 > "$passwords/$database"
  # Every program has the group binas_app in its own database. Only the group
  # <database>_app may connect there, so no program reaches the database of
  # another one.
  cat <<SQL
CREATE ROLE ${database}_app NOLOGIN;
CREATE ROLE ${database}_owner NOLOGIN;
CREATE ROLE ${database}_vault LOGIN CREATEROLE PASSWORD '$(cat "$passwords/$database")';
GRANT binas_app, binas_report, ${database}_app, ${database}_owner TO ${database}_vault WITH ADMIN OPTION, INHERIT FALSE, SET FALSE;
CREATE DATABASE $database OWNER ${database}_owner;
REVOKE ALL ON DATABASE $database FROM PUBLIC;
GRANT CONNECT ON DATABASE $database TO ${database}_app, ${database}_vault;
SQL
done
# The rows of an import wait in a table that is gone when the file is read.
echo "GRANT TEMPORARY ON DATABASE core_$institution TO core_${institution}_app;"
echo "\\connect core_$institution"
cat "$(dirname "$0")/server-log.sql"
