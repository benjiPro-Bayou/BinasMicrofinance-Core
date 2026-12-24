#!/usr/bin/env bash
# The live Vault: its first setup, and later work that needs three of the five
# people. It runs on the computer of an administrator, in the folder that
# plan.py made ("live"). See README.md.
#   live.sh <copy> init <folder>          a new Vault. The folder holds the public PGP keys of the five
#                                         people (five files *.asc); their parts of the key go to live/parts
#   live.sh <copy> prepare                after it was opened: what it needs before institution.sh
#   live.sh <copy> operator <name>        somebody who may give a machine a new access (access.sh).
#                                         Each of the five people needs this too
#   live.sh <copy> end                    takes the access of the administrator back
#   live.sh <copy> administrator start    three people make a new access of an administrator:
#   live.sh <copy> administrator part     … each of them, with the own part on the input
#   live.sh <copy> administrator take     … and the first one takes it into use
# The last three ask who you are: administrator start <name>, part <name> <number>, take <name> <code>.
set -euo pipefail
. "$(dirname "$0")/common.sh"
what=${2:?init, prepare, operator, end or administrator}
umask 077
[ -n "$servers" ] || { echo "$home has no live Vault" >&2; exit 1; }
field() { python3 -c 'import json, sys; print(json.load(sys.stdin)[sys.argv[1]])' "$1"; }

case $what in
  init)
    keys=$(cd "${3:?folder with the public keys}" && pwd)
    files=("$keys"/*.asc)
    [ "${#files[@]}" = 5 ] || { echo "there must be five public keys, *.asc" >&2; exit 1; }
    mkdir -p "$home/vault" "$home/parts"
    VAULT_SERVER=${servers%% *} wait_for_vault
    export VAULT_SERVER=${servers%% *}
    list=()
    for file in "${files[@]}"; do
      # Vault takes the key without its armour.
      list+=("$(python3 -c '
import re, sys
text = open(sys.argv[1]).read().replace("\r", "")
body = re.search(r"-----BEGIN PGP PUBLIC KEY BLOCK-----\n(?:.+\n)*\n(.*?)\n(?:=.{4}\n)?-----END", text, re.S)
print(body.group(1).replace("\n", ""))' "$file")")
    done
    answer=$(printf '%s\n' "${list[@]}" | python3 -c '
import json, sys
print(json.dumps({"secret_shares": 5, "secret_threshold": 3, "pgp_keys": sys.stdin.read().split()}))' |
      in_vault vault write -format=json sys/init -)
    python3 -c '
import json, pathlib, sys
answer = json.load(sys.stdin)
answer = answer.get("data", answer)
home = pathlib.Path(sys.argv[1])
for name, part in zip(sys.argv[2:], answer["keys_base64"]):
    (home / "parts" / (pathlib.Path(name).stem + ".part")).write_text(part + "\n")
(home / "vault" / "administrator").write_text(answer["root_token"] + "\n")' "$home" "${files[@]}" <<< "$answer"
    echo "give each person the own part from $home/parts, then remove that folder; each part opens only with the PGP key of that person"
    ;;
  prepare)
    prepare_vault
    in_vault vault auth enable -path=operators userpass > /dev/null
    accessor=$(in_vault vault auth list -format=json | python3 -c 'import json, sys; print(json.load(sys.stdin)["operators/"]["accessor"])')
    sed "s/OPERATORS/$accessor/" "$vault_folder/policies/operator.hcl" | in_vault vault policy write operator - > /dev/null
    in_vault vault policy write backup - < "$vault_folder/policies/backup.hcl" > /dev/null
    from=$(setting BINAS_VAULT_BACKUP_ADDRESSES)
    in_vault vault write auth/approle/role/backup token_policies=backup token_ttl=10m secret_id_bound_cidrs="$from" token_bound_cidrs="$from" > /dev/null
    mkdir -p "$home/backup"
    in_vault vault read -field=role_id auth/approle/role/backup/role-id > "$home/backup/vault_role"
    in_vault vault write -f -field=secret_id auth/approle/role/backup/secret-id > "$home/backup/vault_secret"
    echo "the machine that takes the backups gets the folder $home/backup, see second-site.sh"
    ;;
  operator)
    name=${3:?which name}
    [[ $name =~ ^[a-z][a-z0-9.-]*$ ]] || { echo "a name has small letters, digits, dots and dashes" >&2; exit 1; }
    password=$(openssl rand -base64 18)
    printf %s "$password" | in_vault vault write "auth/operators/users/$name" password=- token_policies=operator token_ttl=30m token_max_ttl=30m > /dev/null
    echo "$name: $password"
    ;;
  end)
    in_vault vault token revoke -self > /dev/null
    rm -f "$home/vault/administrator"
    echo "nobody is administrator of the Vault any more"
    ;;
  administrator)
    step=${3:?start, part or take}
    as_operator "${4:?who are you}"
    case $step in
      start)
        mkdir -p "$home/vault"
        in_vault vault operator generate-root -init -format=json > "$home/vault/attempt"
        echo "send this number to the three people: $(field nonce < "$home/vault/attempt")"
        ;;
      part) # number of the attempt; the part comes on the input
        nonce=${5:?the number of the attempt}
        in_vault vault operator generate-root -format=json -nonce="$nonce" - | python3 -c '
import json, sys
answer = json.load(sys.stdin)
print(answer["encoded_token"] or answer.get("encoded_root_token") or "%s of %s parts" % (answer["progress"], answer["required"]))'
        ;;
      take)
        token=$(in_vault vault operator generate-root -decode="${5:?what the third part gave}" -otp="$(field otp < "$home/vault/attempt")")
        rm "$home/vault/attempt"
        printf '%s\n' "$token" > "$home/vault/administrator"
        echo "this computer is administrator of the Vault now; take it back with: live.sh $copy end"
        ;;
    esac
    ;;
  *) echo "$what is not known" >&2; exit 1 ;;
esac
