#!/usr/bin/env bash
# Proves on real containers that the message, the report, the partner and the
# client program and the core find each other, that a person can sign in with a code, and that the core works on when
# the others are gone. Needs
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
fail() { echo "FAILED: $*" >&2; compose logs --tail 20 message-a message-b report-a report-b partner-a partner-b client-a client-b core-a >&2 || true; exit 1; }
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
for address in inside/sample/message-settings inside/sample/messages inside/sample/reports; do
  [ "$(curl -s -o /dev/null -w '%{http_code}' -H 'Host: localhost' "http://$BINAS_PORT/$address")" = 404 ] || fail "the entry leads to the inside door"
done

for path in start challenge; do
  method=GET; [ $path = start ] || method=POST
  curl -s --max-time 10 -H 'Host: localhost' -X $method "http://$BINAS_PORT/app/v1/$path" > "$work/answer"
  grep -qE '"main_language":"en"|"nonce":' "$work/answer" || { cat "$work/answer"; fail "the client program does not reach the core: $path"; }
done

echo "2. the first administrator signs in through the entry and hears live when the session ends"
code=$(grep -A3 abel.desta "$work/log" | grep -oE '\b[0-9]{8}\b' | head -1)
[ -n "$code" ] || { cat "$work/log"; fail "no first code"; }
ask() { # method, path, body
  curl -s --max-time 20 -b "$work/cookies" -c "$work/cookies" -H 'Host: localhost' -H 'Content-Type: application/json' -X "$1" "http://$BINAS_PORT/v1/$2" ${3:+-d "$3"}
}
secret=Correct-horse-7-battery
ask POST password/new "{\"username\":\"abel.desta\",\"code\":\"$code\",\"password\":\"$secret\"}" | grep -q done || fail "the first password"
code=$(ask POST sign-in "{\"username\":\"abel.desta\",\"password\":\"$secret\"}" | grep -oE '"test_code":"[0-9]{6}"' | grep -oE '[0-9]{6}') || fail "no code from the test sender"
ask GET offices | grep -q not_signed_in || fail "a password alone opens the system"
ask POST sign-in/code "{\"code\":\"$code\"}" | grep -q setup || fail "the code"
ask GET offices | grep -q setup_first || fail "open without recovery codes"
ask POST me/recovery-codes '{}' | grep -q codes || fail "the recovery codes"
ask GET offices | grep -q '"items"' || fail "signed in, but nothing opens"
# A report comes from the report program, with its own login.
report=$(ask GET reports | grep -oE '"id":"[0-9a-f-]{36}"[^}]*"name":"Open offices"' | head -1 | grep -oE '[0-9a-f-]{36}' | head -1)
[ -n "$report" ] || fail "no reports"
ask POST "reports/$report/run" '{"choices":{}}' | grep -q '"rows":\[\["1"\]\]' || fail "the report shows another number of offices"
# A page listens with the same cookie, whichever core server it reaches.
python3 - "$BINAS_PORT" "$(awk '$6 == "__Host-binas_session" { print $7 }' "$work/cookies")" > "$work/live" <<'LISTEN' &
import socket, sys
host, port = sys.argv[1].split(":")
c = socket.create_connection((host, int(port)), 25)
c.sendall(("GET /v1/live HTTP/1.1\r\nHost: localhost\r\nOrigin: http://localhost\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n"
           "Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: AAAAAAAAAAAAAAAAAAAAAA==\r\n"
           f"Cookie: __Host-binas_session={sys.argv[2]}\r\n\r\n").encode())
while part := c.recv(4096):
    sys.stdout.buffer.write(part)
    sys.stdout.flush()
LISTEN
sleep 2
ask POST me/sign-out | grep -q done || fail "sign out"
hears() { grep -aq '"session"' "$work/live"; }
within 15 hears || fail "the open page does not hear that the session ended"
ask GET offices | grep -q not_signed_in || fail "still signed in"

echo "3. no program reaches the database of the other"
login=$(sql postgres "SELECT rolname FROM pg_roles WHERE rolname LIKE 'v-approle-message-%' LIMIT 1")
[ -n "$login" ] || fail "logins are not from the Vault"
[ "$(sql postgres "SELECT has_database_privilege('$login', 'message_sample', 'CONNECT'), has_database_privilege('$login', 'core_sample', 'CONNECT')")" = "t|f" ] || fail "the message program can open the core database"

login=$(sql postgres "SELECT rolname FROM pg_roles WHERE rolname LIKE 'v-approle-report-%' LIMIT 1")
[ -n "$login" ] || fail "the report program has no login of its own"
[ "$(sql core_sample "SELECT has_table_privilege('$login', 'report.ledger_days', 'SELECT'), has_schema_privilege('$login', 'ledger', 'USAGE'), has_database_privilege('$login', 'message_sample', 'CONNECT')")" = "t|f|f" ] || fail "the report program can read more than its views"

login=$(sql postgres "SELECT rolname FROM pg_roles WHERE rolname LIKE 'v-approle-partner-%' LIMIT 1")
[ -n "$login" ] || fail "the partner program has no login of its own"
[ "$(sql postgres "SELECT has_database_privilege('$login', 'partner_sample', 'CONNECT'), has_database_privilege('$login', 'core_sample', 'CONNECT'), has_database_privilege('$login', 'message_sample', 'CONNECT')")" = "t|f|f" ] || fail "the partner program can open another database"

login=$(sql postgres "SELECT rolname FROM pg_roles WHERE rolname LIKE 'v-approle-client-%' LIMIT 1")
[ -n "$login" ] || fail "the client program has no login of its own"
[ "$(sql postgres "SELECT has_database_privilege('$login', 'client_sample', 'CONNECT'), has_database_privilege('$login', 'core_sample', 'CONNECT'), has_database_privilege('$login', 'message_sample', 'CONNECT')")" = "t|f|f" ] || fail "the client program can open another database"

echo "4. a new release of the message program, and one that does not start"
"$root/deploy/release/release.sh" training two message > "$work/log" 2>&1 || { cat "$work/log"; fail "release"; }
docker build -q -t binas-message:bad --build-arg READY=503 "$root/tests/end-to-end/bad-release" > /dev/null
"$root/deploy/release/release.sh" training bad message > "$work/log" 2>&1 && fail "a bad release was accepted"
[ "$(docker ps --filter name=binas-training-message --format '{{.Image}}' | sort | tr '\n' ' ')" = "binas-message:two binas-message:two " ] || fail "not back on the release before"

"$root/deploy/release/release.sh" training two report > "$work/log" 2>&1 || { cat "$work/log"; fail "release of the report program"; }

"$root/deploy/release/release.sh" training two partner > "$work/log" 2>&1 || { cat "$work/log"; fail "release of the partner program"; }

"$root/deploy/release/release.sh" training two client > "$work/log" 2>&1 || { cat "$work/log"; fail "release of the client program"; }

echo "5. the message, the report, the partner and the client program are gone: the core works on"
compose stop message-a message-b report-a report-b partner-a partner-b client-a client-b > /dev/null 2>&1
for _ in $(seq 20); do answers || fail "the core stopped with the other programs"; done

echo "6. live refuses the test sender"
live() { compose run --rm -T -e BINAS_ENVIRONMENT=live -e BINAS_VAULT_ADDRESS=https://vault:8200 \
  -e BINAS_CORE_ADDRESS=https://core:8081 -e BINAS_MESSAGE_ADDRESS=https://message:8081 -e BINAS_REPORT_ADDRESS=https://report:8081 -e BINAS_PARTNER_ADDRESS=https://partner:8081 "$@" 2>&1 || true; }
for server in core-a message-a; do
  [[ $(live --no-deps "$server" serve) == *"live does not start with BINAS_TEST_SENDER"* ]] || fail "$server started"
done
echo "all six passed"
