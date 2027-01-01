#!/usr/bin/env bash
# Gives one program of one institution its keys, its database logins and its
# access. Run it again to repair or after a change of a policy: keys that exist
# stay as they are.
#   institution.sh <copy> <institution> [core|message|report|partner|client]
# The report program has no database and no keys of its own: it reads the one of
# the core, so run it for the core first.
# Needs in the database: the groups binas_app, binas_report, <database>_app and
# <database>_owner, and the user <database>_vault who may hand them out (see
# new-copy.sh).
set -euo pipefail
. "$(dirname "$0")/common.sh"
institution=${2:?which institution}
[[ $institution =~ ^[a-z][a-z0-9]*$ ]] || { echo "the code of an institution has small letters and digits only" >&2; exit 1; }
program=${3:-core}
case $program in core | message | report | partner | client) ;; *) echo "$program is not known" >&2; exit 1 ;; esac
name=$program-$institution
database=${program}_$institution
who_list="app owner"
if [ "$program" = report ]; then
  database=core_$institution
  who_list=app
fi
access=$home/$program
umask 077

# Data keys are closed with "data". "audit" signs the audit trail. Neither can
# be taken out of the Vault, and neither can be deleted.
if [ "$program" != report ]; then
  in_vault vault write -f "transit/keys/$name-data" type=aes256-gcm96 auto_rotate_period=2160h > /dev/null
fi
if [ "$program" = core ]; then
  in_vault vault write -f "transit/keys/$name-audit" type=ed25519 > /dev/null
fi

# The keys of the doors between the core and the other programs. A new one goes
# in as "key" with the old one as "previous", then the old one is taken out.
for door in core-message core-report core-partner core-client; do
  in_vault sh -ec 'vault kv get -mount=secret "$1" > /dev/null 2>&1 ||
  head -c 32 /dev/urandom | base64 | tr -d "\n" | vault kv put -mount=secret "$1" key=- > /dev/null' sh "inside-$institution/$door"
done

if [ -e "$home/vault/$database" ]; then
  if [ -n "$servers" ]; then
    # All servers of both sites; the one in charge answers.
    where="host=$(setting BINAS_DATABASE_HOSTS) port=5432 sslmode=verify-full sslrootcert=/run/settings/authority.pem target_session_attrs=read-write connect_timeout=3"
  else
    where="host=database port=5432 sslmode=disable"
  fi
  in_vault sh -ec 'read -r password; vault write "database/config/$1" plugin_name=postgresql-database-plugin \
      allowed_roles="$2-app,$2-owner,$3" username="$1_vault" password="$password" \
      connection_url="user={{username}} password={{password}} dbname=$1 $4"
    vault write -f "database/rotate-root/$1"' sh "$database" "$name" "report-$institution-app" "$where" < "$home/vault/$database" > /dev/null
  # From here on only the Vault knows this password.
  rm "$home/vault/$database"
fi
role() { # who, group, life
  in_vault vault write "database/roles/$name-$1" db_name="$database" default_ttl="$3" max_ttl="$3" \
    creation_statements="CREATE ROLE \"{{name}}\" LOGIN PASSWORD '{{password}}' VALID UNTIL '{{expiration}}' IN ROLE $2" \
    revocation_statements='DROP ROLE IF EXISTS "{{name}}"' > /dev/null
}
if [ "$program" = report ]; then
  role app "binas_report, ${database}_app" 1h
else
  role app "binas_app, ${database}_app" 1h
  role owner "${database}_owner" 1h
fi

for who in $who_list; do
  sed "s/INSTITUTION/$institution/g" "$vault_folder/policies/$program-$who.hcl" |
    in_vault vault policy write "$name-$who" - > /dev/null
  # In live, an access works only from the machines with programs. Each machine
  # gets one of its own: access.sh.
  from=$(setting BINAS_PROGRAM_ADDRESSES)
  in_vault vault write "auth/approle/role/$name-$who" token_policies="$name-$who" token_ttl=1h token_max_ttl=24h \
    secret_id_bound_cidrs="$from" token_bound_cidrs="$from" > /dev/null
  [ -z "$servers" ] || continue
  in_vault vault read -field=role_id "auth/approle/role/$name-$who/role-id" > "$access-$who/vault_role"
  in_vault vault write -f -field=secret_id "auth/approle/role/$name-$who/secret-id" > "$access-$who/vault_secret"
  chmod 644 "$access-$who"/vault_*
done
