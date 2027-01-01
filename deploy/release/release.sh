#!/usr/bin/env bash
# Brings a new release of one program to one server at a time. If the new
# server does not get ready, or answers with errors, the old release comes back.
#   release.sh <copy> <release> [core|message|report|partner|client|office-portal|branch-portal|online-portal]
# The database changes run first. They always work with the old release too, so
# going back never needs a change of the database.
set -euo pipefail

copy=${1:?which copy}
new=${2:?which release}
program=${3:-core}
case $program in core | message | report | partner | client | office-portal | branch-portal | online-portal) ;; *) echo "$program is not known" >&2; exit 1 ;; esac
watch=${BINAS_WATCH_SECONDS:-15}
allowed=${BINAS_ALLOWED_ERRORS:-0}
here=$(cd "$(dirname "$0")" && pwd)
home=${BINAS_HOME:-$HOME/.binas}/$copy
compose=(docker compose --env-file "$home/env" -f "$here/../docker/compose.yaml")

exec 9> "$home/release.lock"
flock -n 9 || { echo "another release is running" >&2; exit 1; }

docker image inspect "binas-$program:$new" > /dev/null || { echo "release $new of $program does not exist" >&2; exit 1; }

setting() { sed -n "s/^$1=//p" "$home/env"; }
set_release() {
  sed "s/^$1=.*/$1=$2/" "$home/env" > "$home/env.new"
  mv "$home/env.new" "$home/env"
}
start() { "${compose[@]}" up -d --no-deps --wait --wait-timeout 45 "$1"; }
# The message and the report program are not behind the entry:
# nobody outside asks them. Their own health checks say whether they work.
healthy() { [ "$(docker inspect -f '{{.State.Health.Status}}' "$("${compose[@]}" ps -q "$1")" 2> /dev/null)" = healthy ]; }
# What the entry sees: "UP" or "DOWN", and the answers with status 5xx so far.
entry() {
  if [ "$program" = message ] || [ "$program" = report ]; then
    if [ "$2" = status ]; then healthy "$1" && echo UP || echo DOWN; else healthy "$1" && echo 0 || echo 1000; fi
    return
  fi
  "${compose[@]}" exec -T entry sh -c "echo 'show stat' | socat stdio /tmp/haproxy.sock" |
    awk -F, -v p="$program" -v s="$1" -v f="$2" 'NR == 1 { for (i = 1; i <= NF; i++) c[$i] = i }
      $1 == p && $2 == s { print $c[f] }'
}
entry_up() {
  for _ in $(seq 30); do
    [[ $(entry "$1" status) == UP* ]] && return 0
    sleep 1
  done
  return 1
}
both_up() { entry_up "$program-a" && entry_up "$program-b"; }
key() { tr 'a-z-' 'A-Z_' <<< "$1_RELEASE"; }

both_up || { echo "both servers must work before a release starts" >&2; exit 1; }
old_a=$(setting "$(key "$program-a")")
old_b=$(setting "$(key "$program-b")")
old_worker=$(setting CORE_WORKER_RELEASE)

go_back() {
  echo "release $new failed on $1: going back" >&2
  set_release "$(key "$program-a")" "$old_a"
  set_release "$(key "$program-b")" "$old_b"
  set_release CORE_WORKER_RELEASE "$old_worker"
  start "$program-a"
  entry_up "$program-a"
  start "$program-b"
  entry_up "$program-b"
  if [ "$program" = core ]; then start core-worker; fi
  echo "back on $old_a and $old_b" >&2
  exit 1
}

case $program in
  core) echo "changing the database"; CORE_RELEASE=$new "${compose[@]}" run --rm -T owner migrate ;;
  message) echo "changing the database"; MESSAGE_RELEASE=$new "${compose[@]}" run --rm -T message-owner migrate ;;
  partner) echo "changing the database"; PARTNER_RELEASE=$new "${compose[@]}" run --rm -T partner-owner migrate ;;
  client) echo "changing the database"; CLIENT_RELEASE=$new "${compose[@]}" run --rm -T client-owner migrate ;;
esac

for server in "$program-a" "$program-b"; do
  echo "$server: $new"
  set_release "$(key "$server")" "$new"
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
if [ "$program" = core ]; then
  set_release CORE_WORKER_RELEASE "$new"
  start core-worker || go_back core-worker
fi
echo "release $new of $program runs"
