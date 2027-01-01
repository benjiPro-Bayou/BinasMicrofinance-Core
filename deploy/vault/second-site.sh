#!/usr/bin/env bash
# The Vault of the second site, on its machine.
#   second-site.sh <folder of the machine> backup     every five minutes, from the clock of the machine
#   second-site.sh <folder of the machine> restore    fills the Vault here from the newest backup
# Before the first backup, the folder "backup" that live.sh made goes to
# <folder>/vault-backup/access.
set -euo pipefail
folder=$(cd "${1:?which folder}" && pwd)
what=${2:?backup or restore}
here=$(cd "$(dirname "$0")" && pwd)
export BINAS_HOME=$folder
install -m 644 "$folder/vault/authority.pem" "$folder/vault-backup/authority.pem"
. "$here/common.sh" vault-backup
files=$home/files
umask 077
mkdir -p "$files"
case $what in
  backup)
    VAULT_TOKEN=$(printf '{"role_id": "%s", "secret_id": "%s"}' "$(cat "$home/access/vault_role")" "$(cat "$home/access/vault_secret")" |
      VAULT_TOKEN='' in_vault vault write -field=token auth/approle/login -)
    export VAULT_TOKEN
    "$here/backup.sh" vault-backup "$files/$(date -u +%Y-%m-%dT%H%M%SZ)"
    in_vault vault token revoke -self > /dev/null
    find "$files" -type f -mtime +30 -delete
    ;;
  restore)
    newest=$(ls "$files" | tail -1)
    [ -n "$newest" ] || { echo "there is no backup in $files" >&2; exit 1; }
    BINAS_PART=vault "$here/../live/machine.sh" "$folder" down -v
    BINAS_PART=vault "$here/../live/machine.sh" "$folder" up -d
    own=$(sed -n 's/^VAULT_NAME="\(.*\)"/\1/p' "$folder/env")
    BINAS_VAULT_SERVERS=https://$own:8200 "$here/restore.sh" vault-backup "$files/$newest" > /dev/null
    # Only a fresh start knows that the key now has five parts.
    BINAS_PART=vault "$here/../live/machine.sh" "$folder" restart
    echo "the backup $newest is in; now three of the five people open this Vault: unseal.sh"
    ;;
  *) echo "$what is not known" >&2; exit 1 ;;
esac
