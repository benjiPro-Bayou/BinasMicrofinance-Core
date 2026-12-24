#!/usr/bin/env bash
# Brings the database of a chosen minute back, beside the running one.
#   restore.sh <folder of a machine with a database> <"2027-01-31 14:05:00+03" or newest> [name]
# It needs free space for one more database. When it says that it is ready, look into it:
#   docker exec -it <name> psql -U postgres core_<institution>
# and remove it again, it holds the data of clients:
#   docker rm -f <name>; docker volume rm <name>
# After an emergency the backups are in a new folder, see "switch.py show". For a
# minute after it: BINAS_BACKUPS=binas-<number> restore.sh …
# To bring the whole system back to that minute, see README.md.
set -euo pipefail
folder=$(cd "${1:?which folder}" && pwd)
moment=${2:?which minute, for example \"2027-01-31 14:05:00+03\", or newest}
name=${3:-binas-restored}
set -a
. "$folder/env"
set +a
docker run -d --name "$name" --network "${BINAS_NETWORK:-host}" --entrypoint restore.py --read-only --cap-drop ALL --security-opt no-new-privileges:true \
  -e DATABASE_NAME -e BINAS_SITE -e BINAS_DATABASES -e BINAS_DECIDERS -e BINAS_DATABASE_MEMORY -e BINAS_WITHOUT_STORAGE -e BINAS_BACKUPS \
  -v "$folder/database:/run/settings:ro" -v "$name:/var/lib/postgresql" \
  --tmpfs /run/postgresql:uid=999,gid=999,mode=750 --tmpfs /tmp:uid=999,gid=999,mode=700 --tmpfs /var/spool/pgbackrest:uid=999,gid=999,mode=700 \
  "binas-database:$DATABASE_RELEASE" "$moment" > /dev/null
echo "the restore runs; it is ready when this shows a time:"
echo "  docker exec $name psql -U postgres -Atc \"SELECT pg_last_xact_replay_timestamp() WHERE NOT pg_is_in_recovery()\""
