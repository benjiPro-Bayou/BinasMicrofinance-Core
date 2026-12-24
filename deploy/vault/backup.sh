#!/usr/bin/env bash
# Saves the whole Vault in one file. The file is closed with the key of the
# Vault, so it is worth nothing without the people who hold that key. Without
# the Vault, no personal data in a database backup can be opened again: keep
# both, in different places.
#   backup.sh <copy> <file>
set -euo pipefail
. "$(dirname "$0")/common.sh"
file=${2:?where to}
umask 077
in_vault sh -ec 'f=$(mktemp); trap "rm -f $f" EXIT; vault operator raft snapshot save "$f" >&2; cat "$f"' > "$file.part" || true
[ -s "$file.part" ] || { rm -f "$file.part"; echo "no backup was made" >&2; exit 1; }
mv "$file.part" "$file"
# The page "Secrets vault" of the office portal shows this time.
in_vault vault kv put -mount=secret system/vault-backup at="$(date -u +%Y-%m-%dT%H:%M:%SZ)" > /dev/null
