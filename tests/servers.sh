#!/usr/bin/env bash
# The servers that the backend tests need: a real PostgreSQL, Vault and file
# storage. They keep everything in memory and are gone after "stop".
#   servers.sh start|stop|settings <port>
# The Vault gets the port after it, the storage the one after that, and the copy
# of the database the last one.
set -euo pipefail
port=${2:?which port}
name=binas-test-$port
case ${1:?start, stop or settings} in
  start)
    docker run --rm -d --name "$name-database" -e POSTGRES_PASSWORD=test --tmpfs /var/lib/postgresql \
      -p "127.0.0.1:$port:5432" -p "127.0.0.1:$((port + 1)):8200" -p "127.0.0.1:$((port + 2)):9000" \
      -p "127.0.0.1:$((port + 3)):5433" \
      postgres:19 -c max_connections=400 -c fsync=off -c logging_collector=on -c log_destination=jsonlog
    # They share one network, so the Vault finds the database on 127.0.0.1.
    docker run --rm -d --name "$name-vault" --network "container:$name-database" -e SKIP_SETCAP=1 \
      -e VAULT_DEV_ROOT_TOKEN_ID=test hashicorp/vault:2.2.3 server -dev -dev-listen-address=0.0.0.0:8200
    docker run --rm -d --name "$name-storage" --network "container:$name-database" --tmpfs /data \
      -e ROOT_ACCESS_KEY=test -e ROOT_SECRET_KEY=testtest --entrypoint sh versity/versitygw:v1.12.0 \
      -c 'mkdir -p /data/files /data/versions && exec versitygw --port :9000 posix --versioning-dir /data/versions /data/files'
    for _ in $(seq 120); do
      docker exec "$name-database" pg_isready -q -h 127.0.0.1 &&
        curl -s -o /dev/null "http://127.0.0.1:$((port + 1))/v1/sys/health" &&
        curl -s -o /dev/null "http://127.0.0.1:$((port + 2))/" && ready=1 && break
      sleep 0.5
    done
    [ -n "${ready:-}" ] || { echo "the servers for the tests do not start" >&2; exit 1; }
    # A copy that follows the database, for the tests of the reports.
    docker run --rm -d --name "$name-copy" --network "container:$name-database" --user postgres --tmpfs /copy:uid=999,mode=700 \
      --entrypoint sh postgres:19 -c 'pg_basebackup -h 127.0.0.1 -D /copy/data -R -c fast && exec postgres -D /copy/data -p 5433 -c max_connections=400 -c listen_addresses="*" -c fsync=off -c logging_collector=off'
    for _ in $(seq 120); do
      docker exec "$name-database" pg_isready -q -h 127.0.0.1 -p 5433 && exit 0
      sleep 0.5
    done
    echo "the copy of the database does not start" >&2
    exit 1
    ;;
  stop)
    docker stop "$name-copy" "$name-storage" "$name-vault" "$name-database"
    ;;
  settings)
    echo "env TEST_DATABASE_URL=postgres://postgres:test@127.0.0.1:$port/postgres" \
      "TEST_VAULT_ADDRESS=http://127.0.0.1:$((port + 1)) TEST_VAULT_TOKEN=test TEST_STORAGE=127.0.0.1:$((port + 2)) TEST_DATABASE_COPY=127.0.0.1:$((port + 3))"
    ;;
esac
