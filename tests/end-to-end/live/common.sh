# Shared by the tests of the live setup. Every machine of the plan is a
# network of its own with the address and the firewall from the plan, and the
# containers of that machine run in it. So the files of deploy/live are used as
# they are; only the network of the host is replaced (the *.yaml beside this).
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)
work=${BINAS_WORK:-$(mktemp -d)} # given only to look at a run that was kept
export BINAS_OPEN_FILES=${BINAS_OPEN_FILES:-4000} # what a small computer allows
export BINAS_AUTHORITY_PASSWORD=sample BINAS_OVERRIDE=$root/tests/end-to-end/live
prefix=${BINAS_PREFIX:-binas-live-$$}
machines=$work/machines
tools=nicolaka/netshoot:v0.14

finish() {
  local code=$? all
  set +e
  if [ -n "${BINAS_KEEP:-}" ]; then echo "everything still runs, see $work and $prefix-*" >&2; exit $code; fi
  all=$(docker ps -aq --filter "label=binas.test=$prefix"; docker ps -aq --filter "name=^$prefix-")
  for folder in "$machines"/*/; do
    [ -e "$folder/parts" ] && machine "$(basename "$folder")" --profile owner down -v --timeout 2 > /dev/null 2>&1 &
  done
  wait
  # shellcheck disable=SC2086
  [ -z "$all" ] || docker rm -f $all > /dev/null 2>&1
  docker network rm "$prefix" > /dev/null 2>&1
  docker volume ls -q --filter "name=^$prefix-" | xargs -r docker volume rm > /dev/null 2>&1
  docker run --rm -v "$work:/work" alpine:3 sh -c 'rm -rf /work/*' > /dev/null 2>&1 # some files belong to others
  rm -rf "$work"
  exit $code
}
trap finish EXIT
fail() { echo "FAILED: $*" >&2; command -v show > /dev/null && show >&2; exit 1; }
within() { # seconds, command
  local end=$((SECONDS + $1)); shift
  until "$@"; do [ $SECONDS -lt $end ] || return 1; sleep 1; done
}
step() { echo "$(date +%T) $*"; }

# machine <name> <command of docker compose…>. BINAS_PART chooses one part.
machine() {
  local name=$1; shift
  BINAS_TEST_MACHINE=$prefix-$name BINAS_MACHINE=$prefix-$name BINAS_MEASURED=$prefix-$name-measured \
    "$root/deploy/live/machine.sh" "$machines/$name" "$@"
}
part() { local name=$1 which=$2; shift 2; BINAS_PART=$which machine "$name" "$@"; }

# Makes the folders, the certificates and the empty machines.
prepare() { # plan
  "$root/deploy/live/plan.py" "$1" "$machines"
  local certificate=$root/deploy/certificates/certificate.sh folder name address
  "$certificate" authority "$work/authority"
  docker network create --subnet 10.77.0.0/16 "$prefix" > /dev/null
  hosts=()
  while read -r address name; do hosts+=(--add-host "$name:$address"); done < "$machines/live/names"
  install -m 644 "$work/authority/authority.pem" "$machines/live/authority.pem"
  for folder in "$machines"/*/; do
    name=$(basename "$folder")
    [ "$name" = live ] && continue
    "$certificate" request "$folder" > /dev/null
    "$certificate" sign "$work/authority" "$folder/requests" > /dev/null
    "$certificate" use "$folder" "$folder/requests"
    touch "$folder/parts"
    address=$(sed -n 's/^BINAS_ADDRESS="\(.*\)"/\1/p' "$folder/env")
    docker run -d --name "$prefix-$name" --label "binas.test=$prefix" --network "$prefix" --ip "$address" "${hosts[@]}" \
      --cap-add NET_ADMIN --cap-add NET_RAW -v "$folder:/machine:ro" "$tools" \
      sh -c 'nft -f /machine/firewall.nft && exec sleep infinity' > /dev/null
  done
}
address() { sed -n 's/^BINAS_ADDRESS="\(.*\)"/\1/p' "$machines/$1/env"; }

storages() { # prepares both storages and gives their access to the databases
  local m
  for m in "$@"; do
    if [ "$m" != "$1" ]; then # the second one takes the same access
      mkdir -m 700 "$machines/$m/storage/given"
      cp "$machines/$1/storage/given/"{audit,files} "$machines/$m/storage/given/"
    fi
    printf 'ROOT_ACCESS_KEY=%s\nROOT_SECRET_KEY=%s\n' "$(openssl rand -hex 10)" "$(openssl rand -hex 20)" > "$machines/$m/storage/env"
    part "$m" storage up -d > /dev/null 2>&1 || fail "storage of $m"
    BINAS_NETWORK=container:$prefix-$m "$root/deploy/live/storage.sh" "$machines/$m" > "$work/log" 2>&1 || { cat "$work/log"; fail "storage of $m"; }
  done
}
backup_settings() { # machines with a database
  local m
  python3 - "$machines"/*/storage/given/backup.json > "$work/backup.json" <<'JOIN'
import json, secrets, sys
print(json.dumps({"storages": [json.load(open(f)) for f in sys.argv[1:]], "password": secrets.token_hex(32)}))
JOIN
  for m in "$@"; do install -m 644 "$work/backup.json" "$machines/$m/database/backup.json"; done
}
# db <number> <command…> runs something in a database server.
db() { local n=$1; shift; docker exec -i "database-$n.binas.internal" "$@"; }
sql() { local n=$1; shift; db "$n" psql -v ON_ERROR_STOP=1 -AtqX -h /run/postgresql -U postgres "$@"; }
role() { db "$1" python3 -c 'import sys; sys.path.insert(0, "/opt/binas"); from common import state, NAME; print((state(NAME) or {}).get("role"))'; }
is_role() { [ "$(role "$1" 2> /dev/null)" = "$2" ]; }

# The Vault: five people with a PGP key each, three needed.
people=(abel hana meron samuel tigist)
live() { local script=$1; shift; BINAS_HOME=$machines BINAS_NETWORK=container:$prefix-admin "$root/deploy/vault/$script" live "$@"; }
gives() { # person, script and more: opens the own part and gives it
  local who=$1; shift
  base64 -d "$machines/live/parts/$who.part" | gpg --homedir "$work/people/$who" --batch --quiet --decrypt 2> /dev/null | live "$@"
}
open_vaults() { local who; for who in "$@"; do gives "$who" unseal.sh; done; }
is_open() { docker exec -e VAULT_CACERT=/run/settings/authority.pem -e "VAULT_ADDR=https://vault-$1.binas.internal:8200" "vault-$1.binas.internal" vault status > /dev/null 2>&1; }
all_open() { is_open 1 && is_open 2 && is_open 3; }
vaults() { # the first setup, as in deploy/vault/README.md
  local who m
  docker run -d --name "$prefix-admin" --label "binas.test=$prefix" --network "$prefix" --ip 10.77.9.2 "${hosts[@]}" "$tools" sleep infinity > /dev/null
  mkdir -p "$work/people/keys"
  for who in "${people[@]}"; do
    mkdir -m 700 "$work/people/$who"
    gpg --homedir "$work/people/$who" --batch --quiet --passphrase "" --quick-gen-key "$who@example.et" future-default default never 2> /dev/null
    gpg --homedir "$work/people/$who" --armor --export > "$work/people/keys/$who.asc"
  done
  for m in small-a small-b small-c; do part $m vault up -d > /dev/null 2>&1; done
  live live.sh init "$work/people/keys"
  open_vaults abel hana meron > /dev/null
  again() { open_vaults abel hana meron > /dev/null; all_open; }
  within 60 again || fail "the three Vaults do not open"
  live live.sh prepare
}
institution() { # databases, logins and keys of the institution "sample"
  local n=1 program
  is_role 1 primary || n=2
  "$root/deploy/database/institution.sh" "$machines/live/vault" sample | db "$n" psql -v ON_ERROR_STOP=1 -q -U postgres postgres
  for program in core message report partner client; do live institution.sh sample "$program"; done
  password=$(live live.sh operator worku | cut -d' ' -f2)
}
access() { # machine
  mkdir -p "$machines/$1/run"
  BINAS_OPERATOR_PASSWORD=$password live access.sh "$1" worku | tar -xC "$machines/$1/run"
}
