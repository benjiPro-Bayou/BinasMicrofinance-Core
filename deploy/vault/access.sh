#!/usr/bin/env bash
# Gives the programs of one machine their access to the live Vault: at its first
# start and after each restart of the machine, because the access lies in memory
# only. An operator runs it (live.sh operator) and types the own password.
#   access.sh <copy> <machine> <name of the operator> | ssh <machine> sudo tar -xC /run/binas
set -euo pipefail
. "$(dirname "$0")/common.sh"
machine=${2:?which machine}
operator=${3:?who are you}
umask 077
address=$(setting BINAS_PROGRAM_MACHINES | tr ' ' '\n' | sed -n "s/^$machine=//p")
[ -n "$address" ] || { echo "$machine has no programs in the plan" >&2; exit 1; }
if [ -t 0 ]; then read -rsp "password of $operator: " password; echo >&2; else read -r password; fi
VAULT_TOKEN=$(in_vault vault write -field=token "auth/operators/login/$operator" password=- <<< "$password")
export VAULT_TOKEN
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
for program in core-app core-owner message-app message-owner report-app; do
  folder=$home/../$machine/$program
  mkdir -m 755 "$work/$program"
  code=$(python3 -c 'import json, sys; print(json.load(open(sys.argv[1]))[0]["code"])' "$folder/institutions.json")
  role=${program%-*}-$code-${program#*-}
  in_vault vault read -field=role_id "auth/approle/role/$role/role-id" > "$work/$program/vault_role"
  in_vault vault write -field=secret_id "auth/approle/role/$role/secret-id" cidr_list="$address/32" > "$work/$program/vault_secret"
  chmod 644 "$work/$program"/vault_*
done
in_vault vault token revoke -self > /dev/null
tar -cC "$work" .
