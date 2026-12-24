#!/usr/bin/env bash
# Proves on real containers that the message program and the core find each
# other, and that the core works on when the message program is gone. Needs
# Docker and the images :one and :two (make images).
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
export BINAS_HOME=$work/home BINAS_PORT=127.0.0.1:18100 BINAS_WATCH_SECONDS=${BINAS_WATCH_SECONDS:-3} BINAS_TEST_SENDER=on
compose() { docker compose --env-file "$BINAS_HOME/training/env" -f "$root/deploy/docker/compose.yaml" "$@"; }
finish() {
  [ -e "$BINAS_HOME/training/env" ] && compose --profile owner down -v > /dev/null 2>&1
  rm -rf "$work"
}
trap finish EXIT
fail() { echo "FAILED: $*" >&2; compose logs --tail 20 message-a message-b core-a >&2 || true; exit 1; }
sql() { compose exec -T database psql -v ON_ERROR_STOP=1 -At -U postgres "$1" -c "$2"; }
answers() { [ "$(curl -s -o /dev/null -w '%{http_code}' --max-time 5 -H 'Host: localhost' "http://$BINAS_PORT/v1/system")" = 200 ]; }
within() { # seconds, command
  local end=$((SECONDS + $1)); shift
  until "$@"; do [ $SECONDS -lt $end ] || return 1; sleep 0.5; done
}

"$root/deploy/environments/new-copy.sh" training one > "$work/log" 2>&1 || { cat "$work/log"; fail "new copy"; }

echo "1. the message program reads the settings of the core through the inside door"
kinds() { [ "$(sql message_sample "SELECT jsonb_array_length(content->'rules') FROM delivery.settings")" -ge 1 ] 2> /dev/null; }
within 20 kinds || fail "no settings"
for address in inside/sample/message-settings inside/sample/messages; do
  [ "$(curl -s -o /dev/null -w '%{http_code}' -H 'Host: localhost' "http://$BINAS_PORT/$address")" = 404 ] || fail "the entry leads to the inside door"
done

echo "2. no program reaches the database of the other"
login=$(sql postgres "SELECT rolname FROM pg_roles WHERE rolname LIKE 'v-approle-message-%' LIMIT 1")
[ -n "$login" ] || fail "logins are not from the Vault"
[ "$(sql postgres "SELECT has_database_privilege('$login', 'message_sample', 'CONNECT'), has_database_privilege('$login', 'core_sample', 'CONNECT')")" = "t|f" ] || fail "the message program can open the core database"

echo "3. a new release of the message program, and one that does not start"
"$root/deploy/release/release.sh" training two message > "$work/log" 2>&1 || { cat "$work/log"; fail "release"; }
docker build -q -t binas-message:bad --build-arg READY=503 "$root/tests/end-to-end/bad-release" > /dev/null
"$root/deploy/release/release.sh" training bad message > "$work/log" 2>&1 && fail "a bad release was accepted"
[ "$(docker ps --filter name=binas-training-message --format '{{.Image}}' | sort | tr '\n' ' ')" = "binas-message:two binas-message:two " ] || fail "not back on the release before"

echo "4. the message program is gone: the core works on"
compose stop message-a message-b > /dev/null 2>&1
for _ in $(seq 20); do answers || fail "the core stopped with the message program"; done

echo "5. live refuses the test sender"
live() { compose run --rm -T -e BINAS_ENVIRONMENT=live -e BINAS_VAULT_ADDRESS=https://vault:8200 \
  -e BINAS_CORE_ADDRESS=https://core:8081 -e BINAS_MESSAGE_ADDRESS=https://message:8081 "$@" 2>&1 || true; }
for server in core-a message-a; do
  [[ $(live --no-deps "$server" serve) == *"live does not start with BINAS_TEST_SENDER"* ]] || fail "$server started"
done
echo "all five passed"
