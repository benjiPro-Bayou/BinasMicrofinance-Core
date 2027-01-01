#!/usr/bin/env bash
# Runs the tests of the backend on the servers that run at a port (servers.sh).
# The tests of the core program take longest, so GitHub shares them out:
#
#   backend.sh <port>          everything
#   backend.sh <port> rest     everything but the tests of the core program
#   backend.sh <port> 1/3      the first third of the tests of the core program
set -euo pipefail
cd "$(dirname "$0")/../backend"
port=$1
part=${2:-}
long=binascore.local/backend/core/internal/app
what=(./...)
if [ "$part" = rest ]; then
  mapfile -t what < <(go list ./... | grep -vx "$long")
elif [ -n "$part" ]; then
  list=$(go test -race -list . "$long")
  names=$(awk -v n="${part%/*}" -v of="${part#*/}" '/^Test/ && seen++ % of == n - 1 { print $1 }' <<< "$list" | paste -sd '|')
  [ -n "$names" ] || { echo "$part has no tests" >&2; exit 1; }
  what=("$long" -run "^($names)\$")
fi
$(../tests/servers.sh settings "$port") go test -race -timeout 25m "${what[@]}"
