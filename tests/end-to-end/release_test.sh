#!/usr/bin/env bash
# Proves on real containers that a release does not lose a request, and that a
# bad release goes back by itself. Needs Docker and the images :one and :two
# (make images).
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
export BINAS_HOME=$work/home BINAS_PORT=127.0.0.1:18080 BINAS_WATCH_SECONDS=${BINAS_WATCH_SECONDS:-5}
address=http://$BINAS_PORT/v1/system
compose() { docker compose --env-file "$BINAS_HOME/test/env" -f "$root/deploy/docker/compose.yaml" "$@"; }
finish() {
  touch "$work/stop"
  [ -e "$BINAS_HOME/test/env" ] && compose --profile owner down -v > /dev/null 2>&1
  rm -rf "$work"
}
trap finish EXIT
fail() { echo "FAILED: $*" >&2; exit 1; }
releases() { docker ps --filter name=binas-test-core --format '{{.Image}}' | sort | tr '\n' ' '; }

# Two bad releases: one never gets ready, one is ready but answers with errors.
docker build -q -t binas-core:bad-errors "$root/tests/end-to-end/bad-release" > /dev/null
docker build -q -t binas-core:bad-never --build-arg READY=503 "$root/tests/end-to-end/bad-release" > /dev/null

BINAS_PORT=$BINAS_PORT "$root/deploy/environments/new-copy.sh" test one > "$work/log" 2>&1 || { cat "$work/log"; fail "new copy"; }
[ "$(curl -s -o /dev/null -w '%{http_code}' -H 'Host: localhost' "http://$BINAS_PORT/v1/health/ready")" = 404 ] || fail "health is open to everybody"

# For every request, Docker's port forwarder opens one more connection, and the
# port of that one stays blocked for a minute. The short pause keeps the test
# below the 28,000 ports of the machine; without it, the forwarder itself
# refuses requests, whatever the release does.
traffic() { # [address]: four senders until the file "stop" exists
  local address=${1:-$address}
  rm -f "$work/stop" "$work"/answers.*
  for n in 1 2 3 4; do
    while [ ! -e "$work/stop" ]; do
      curl -s -o /dev/null --max-time 10 -H 'Host: localhost' -w '%{http_code} %{errormsg}\n' "$address" || true
      sleep 0.02
    done > "$work/answers.$n" &
  done
}
settle() { touch "$work/stop"; wait; sed 's/ $//' "$work"/answers.* | sort | uniq -c | tr -s ' \n' ' '; }

echo "1. a good release while requests keep coming"
traffic
"$root/deploy/release/release.sh" test two > "$work/log" 2>&1 || { cat "$work/log"; fail "good release"; }
answers=$(settle)
echo "   answers:$answers"
[[ $answers =~ ^\ [0-9]+\ 200\ $ ]] || fail "requests were lost"
[ "$(releases)" = "binas-core:two binas-core:two binas-core:two " ] || fail "running: $(releases)"

echo "2. a release that never gets ready"
traffic
"$root/deploy/release/release.sh" test bad-never > "$work/log" 2>&1 && fail "it was accepted"
answers=$(settle)
echo "   answers:$answers"
[[ $answers =~ ^\ [0-9]+\ 200\ $ ]] || fail "requests were lost"
[ "$(releases)" = "binas-core:two binas-core:two binas-core:two " ] || fail "running: $(releases)"

echo "3. a release that answers with errors"
traffic
"$root/deploy/release/release.sh" test bad-errors > "$work/log" 2>&1 && fail "it was accepted"
answers=$(settle)
echo "   answers:$answers"
[ "$(releases)" = "binas-core:two binas-core:two binas-core:two " ] || fail "running: $(releases)"
[ "$(curl -s -o /dev/null -w '%{http_code}' -H 'Host: localhost' "$address")" = 200 ] || fail "not working after going back"

echo "4. one server stops"
compose stop core-a > /dev/null 2>&1
for _ in $(seq 20); do
  [ "$(curl -s -o /dev/null -w '%{http_code}' -H 'Host: localhost' "$address")" = 200 ] || fail "one server down stopped the system"
done
"$root/deploy/release/release.sh" test one > /dev/null 2>&1 && fail "a release started with one server down"
compose start core-a > /dev/null 2>&1

echo "5. a release of each portal while people open pages"
[ "$(curl -s -o /dev/null -w '%{http_code}' -H 'Host: localhost' "http://$BINAS_PORT/other")" = 404 ] || fail "an unknown address answers"
portal() { # name, a page and a word on it
  local page answers
  page=$(curl -s -H 'Host: localhost' "http://$BINAS_PORT/$1/$2")
  [[ $page == *"$3"* ]] || fail "the $1 portal shows no page"
  traffic "http://$BINAS_PORT/$1/$2"
  "$root/deploy/release/release.sh" test two "$1-portal" > "$work/log" 2>&1 || { cat "$work/log"; fail "release of the $1 portal"; }
  answers=$(settle)
  echo "   $1, answers:$answers"
  [[ $answers =~ ^\ [0-9]+\ 200\ $ ]] || fail "pages were lost"
  [ "$(docker ps --filter "name=binas-test-$1" --format '{{.Image}}' | sort -u)" = "binas-$1-portal:two" ] || fail "the $1 portal did not change"
}
portal office administration/offices Offices
portal branch teller/deposit Deposit
portal online help "Online banking"
echo "all five passed"
