#!/usr/bin/env bash
# A test copy for trying everything by hand, filled with five weeks of work of
# invented people. Docker and Node have to be there; it takes about ten minutes
# the first time.
#   try-out.sh          makes the copy, or starts it again after a stop
#   try-out.sh again    throws the copy away and makes a new one
#   try-out.sh behind   does the same as the first without this window
#   try-out.sh show     shows how far that is, and at the end the addresses; in
#                       a Codespace it goes on, see below
# In a GitHub Codespace it also answers on the address that GitHub gives.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
export BINAS_HOME=${BINAS_HOME:-$HOME/.binas} BINAS_PORT=${BINAS_PORT:-127.0.0.1:8080}
home=$BINAS_HOME/test
release=try-out
port=${BINAS_PORT##*:}
local=http://localhost:$port
address=$local
hosts=localhost
outside() { echo "http://localhost:$1"; }
if [ -n "${CODESPACE_NAME:-}" ]; then
  outside() { echo "https://$CODESPACE_NAME-$1.${GITHUB_CODESPACES_PORT_FORWARDING_DOMAIN:-app.github.dev}"; }
  hosts=localhost,$CODESPACE_NAME-$port.${GITHUB_CODESPACES_PORT_FORWARDING_DOMAIN:-app.github.dev}
  address=https://${hosts#*,}
fi
log=$BINAS_HOME/try-out.log
mkdir -p "$BINAS_HOME"

# The two phone apps are pages in a browser here, each on a port of its own.
in_copy() { docker compose --env-file "$home/env" -f "$here/../docker/compose.yaml" -f "$here/phones.yaml" "$@"; }

case ${1:-} in
  behind)
    : > "$log"
    # A phone that sleeps closes its window, and the work must go on.
    setsid nohup bash -c '"$1" && echo "done" || echo "it stopped with a mistake; once more: deploy/environments/try-out.sh again"' - "$0" > "$log" 2>&1 < /dev/null &
    exit
    ;;
  show)
    echo "This takes about ten minutes the first time. You can close this window."
    # When sed has seen the end, tail is stopped by its next line.
    tail -n +1 -f "$log" | sed '/^done$/q; /^it stopped with a mistake/q' || true
    # GitHub stops a machine whose terminal is quiet for half an hour. A line
    # for each time that somebody used the portals keeps it on, and only then.
    while [ -n "${CODESPACE_NAME:-}" ] && [ -e "$home/filled" ]; do
      used=$(in_copy logs --since 4m core-a core-b 2> /dev/null | grep '"msg":"request"' | grep -cv '"route":"GET /v1/live"' || true)
      if [ "$used" -gt 0 ]; then
        echo "$(TZ=Africa/Addis_Ababa date +%H:%M)  the portals are in use, so this machine stays on"
      fi
      sleep 240
    done
    exit
    ;;
esac

for _ in $(seq 60); do docker info > /dev/null 2>&1 && break; sleep 1; done
docker info > /dev/null 2>&1 || { echo "Docker does not run here" >&2; exit 1; }

# A copy that was not finished helps nobody.
if [ "${1:-}" = again ] || { [ -e "$home" ] && [ ! -e "$home/filled" ]; }; then
  if [ -e "$home/env" ]; then in_copy --profile owner down --volumes --remove-orphans; fi
  rm -rf "$home"
fi

if [ ! -e "$home" ]; then
  echo "1 of 3: building the programs"
  make -C "$root" images RELEASE=$release
  # shellcheck disable=SC2086 # more settings for docker, as in the Makefile
  docker build -f "$root/deploy/docker/phones.Dockerfile" ${BUILD_ARGS:-} -t binas-phones:$release "$root/frontend"
  echo "2 of 3: starting a new copy"
  # It begins on a Monday about five weeks ago. Until today is reached, a
  # night ends only when the script says so.
  today=$(TZ=Africa/Addis_Ababa date +%F)
  first=$(date -d "$today - $((27 + $(date -d "$today" +%u))) days" +%F)
  BINAS_TEST_SENDER=on BINAS_NIGHTS_BY_HAND=on BINAS_FIRST_DAY=$first BINAS_OPEN_FILES=${BINAS_OPEN_FILES:-10000} \
    "$here/new-copy.sh" test $release "$hosts" | tee "$home.log"
  mapfile -t codes < <(sed -n 's/^code for the first password: //p' "$home.log")
  rm "$home.log"
  echo "3 of 3: five weeks of work"
  BINAS_AT=$local node "$root/tests/first-branch/play.mjs" "$home/sample-password" "${codes[@]}"
  sed -i 's/^BINAS_NIGHTS_BY_HAND=.*/BINAS_NIGHTS_BY_HAND=off/' "$home/env"
  in_copy up -d --wait core-a core-b core-worker
  in_copy up -d phones
  touch "$home/filled"
else
  in_copy up -d database vault storage
  "$here/../vault/unseal.sh" test
  in_copy up -d --wait core-a core-b core-worker message-a message-b report-a report-b partner-a partner-b client-a client-b office-portal-a office-portal-b branch-portal-a branch-portal-b online-portal-a online-portal-b entry phones
fi

cat <<TEXT

  Binas Core is ready.

  Office portal   $address/office
  Branch portal   $address/branch
  Online banking  $address/online
  Client app      $(outside 8081)
  Field app       $(outside 8082)
  Password        $(cat "$home/sample-password")   (the same for everybody)

  abel.desta      Administrator       martha.assefa   Teller, Bole
  samuel.lema     Branch manager      ruth.kebede     Supervisor, Bole
  selam.girma     Loan officer        helen.desalegn  Accountant
  rahel.tefera    Compliance officer  yared.bekele    Finance manager

  Clients who can join the client app (account, first name, last name, phone):

$(sed 's/^/  /' "$home/clients-for-the-app" 2> /dev/null)

  The code of each sign in is on the screen. More people and things to try:
  docs/guides/try-out.md
TEXT
