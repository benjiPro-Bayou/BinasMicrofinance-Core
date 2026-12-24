#!/usr/bin/env bash
# Brings a new release to one core server at a time. If the new server does not
# get ready, or answers with errors, the old release comes back.
#   release.sh <copy> <release>
# The database changes run first. They always work with the old release too, so
# going back never needs a change of the database.
set -euo pipefail

copy=${1:?which copy}
new=${2:?which release}
watch=${BINAS_WATCH_SECONDS:-15}
allowed=${BINAS_ALLOWED_ERRORS:-0}
here=$(cd "$(dirname "$0")" && pwd)
home=${BINAS_HOME:-$HOME/.binas}/$copy
compose=(docker compose --env-file "$home/env" -f "$here/../docker/compose.yaml")

exec 9> "$home/release.lock"
flock -n 9 || { echo "another release is running" >&2; exit 1; }

docker image inspect "binas-core:$new" > /dev/null || { echo "release $new does not exist" >&2; exit 1; }

setting() { sed -n "s/^$1=//p" "$home/env"; }
set_release() {
  sed "s/^$1=.*/$1=$2/" "$home/env" > "$home/env.new"
  mv "$home/env.new" "$home/env"
}
start() { "${compose[@]}" up -d --no-deps --wait --wait-timeout 45 "$1"; }
# What the entry sees: "UP" or "DOWN", and the answers with status 5xx so far.
entry() {
  "${compose[@]}" exec -T entry sh -c "echo 'show stat' | socat stdio /tmp/haproxy.sock" |
    awk -F, -v s="$1" -v f="$2" 'NR == 1 { for (i = 1; i <= NF; i++) c[$i] = i }
      $1 == "core" && $2 == s { print $c[f] }'
}
entry_up() {
  for _ in $(seq 30); do
    [[ $(entry "$1" status) == UP* ]] && return 0
    sleep 1
  done
  return 1
}
both_up() { entry_up core-a && entry_up core-b; }

both_up || { echo "both servers must work before a release starts" >&2; exit 1; }
old_a=$(setting CORE_A_RELEASE)
old_b=$(setting CORE_B_RELEASE)
old_worker=$(setting CORE_WORKER_RELEASE)

go_back() {
  echo "release $new failed on $1: going back" >&2
  set_release CORE_A_RELEASE "$old_a"
  set_release CORE_B_RELEASE "$old_b"
  set_release CORE_WORKER_RELEASE "$old_worker"
  start core-a
  entry_up core-a
  start core-b
  entry_up core-b
  start core-worker
  echo "back on $old_a and $old_b" >&2
  exit 1
}

echo "changing the database"
CORE_RELEASE=$new "${compose[@]}" run --rm -T owner migrate

for server in core-a core-b; do
  key=$([ "$server" = core-a ] && echo CORE_A_RELEASE || echo CORE_B_RELEASE)
  echo "$server: $new"
  set_release "$key" "$new"
  start "$server" || go_back "$server"
  entry_up "$server" || go_back "$server"
  errors=$(entry "$server" hrsp_5xx)
  for _ in $(seq "$watch"); do
    sleep 1
    more=$(($(entry "$server" hrsp_5xx) - errors))
    if [ "$more" -gt "$allowed" ]; then
      echo "$server: $more errors" >&2
      go_back "$server"
    fi
  done
  entry_up "$server" || go_back "$server"
done
# The worker last: nobody waits for it, and it does not answer requests.
set_release CORE_WORKER_RELEASE "$new"
start core-worker || go_back core-worker
echo "release $new runs on both servers and the worker"
