#!/usr/bin/env bash
# Gives the core program of one institution its keys, its database logins and
# its access. Run it again to repair or after a change of a policy: keys that
# exist stay as they are.
#   institution.sh <copy> <institution>
# Needs in the database: the groups binas_app and <database>_owner, and the
# user vault_admin who may hand them out (see new-copy.sh).
set -euo pipefail
. "$(dirname "$0")/common.sh"
institution=${2:?which institution}
[[ $institution =~ ^[a-z][a-z0-9]*$ ]] || { echo "the code of an institution has small letters and digits only" >&2; exit 1; }
name=core-$institution
database=core_$institution
umask 077

# Data keys are closed with "data". "audit" signs the audit trail. Neither can
# be taken out of the Vault, and neither can be deleted.
in_vault vault write -f "transit/keys/$name-data" type=aes256-gcm96 auto_rotate_period=2160h > /dev/null
in_vault vault write -f "transit/keys/$name-audit" type=ed25519 > /dev/null

if [ -e "$home/vault/database_admin" ]; then
  in_vault sh -ec 'read -r password; vault write "database/config/$1" plugin_name=postgresql-database-plugin \
      allowed_roles="$2-app,$2-owner" username=vault_admin password="$password" \
      connection_url="postgresql://{{username}}:{{password}}@database:5432/$1?sslmode=disable"
    vault write -f "database/rotate-root/$1"' sh "$database" "$name" < "$home/vault/database_admin" > /dev/null
  # From here on only the Vault knows this password.
  rm "$home/vault/database_admin"
fi
role() { # who, group, life
  in_vault vault write "database/roles/$name-$1" db_name="$database" default_ttl="$3" max_ttl="$3" \
    creation_statements="CREATE ROLE \"{{name}}\" LOGIN PASSWORD '{{password}}' VALID UNTIL '{{expiration}}' IN ROLE $2" \
    revocation_statements='DROP ROLE IF EXISTS "{{name}}"' > /dev/null
}
role app binas_app 1h
role owner "${database}_owner" 1h

for who in app owner; do
  sed "s/INSTITUTION/$institution/g" "$vault_folder/policies/core-$who.hcl" |
    in_vault vault policy write "$name-$who" - > /dev/null
  in_vault vault write "auth/approle/role/$name-$who" token_policies="$name-$who" token_ttl=1h token_max_ttl=24h > /dev/null
  in_vault vault read -field=role_id "auth/approle/role/$name-$who/role-id" > "$home/$who/vault_role"
  in_vault vault write -f -field=secret_id "auth/approle/role/$name-$who/secret-id" > "$home/$who/vault_secret"
  chmod 644 "$home/$who"/vault_*
done
