#!/usr/bin/env bash
# Prepares the storage of one site, on its machine, after its first start.
#   storage.sh <folder of the machine>
# It makes two users and writes their access into <folder>/storage/given:
#   backup.json   for the machines with a database of BOTH sites (database/backup.json)
#   audit         for the Vault: the copies of the audit trail
# The user for backups can save and remove files, but every older version of a
# file stays for 30 days ("clean" removes them after that). So somebody who
# holds a database server cannot destroy the backups.
#   storage.sh <folder of the machine> clean    once a day, from the clock of the machine
set -euo pipefail
umask 077
folder=$(cd "${1:?which folder}" && pwd)
name=$(sed -n 's/^STORAGE_NAME="\(.*\)"/\1/p' "$folder/env")
number=${name#storage-}
number=${number%%.*}
site=$(sed -n 's/^BINAS_SITE="\(.*\)"/\1/p' "$folder/env")
days=${BINAS_KEEP_VERSIONS_DAYS:-30}

if [ "${2:-}" = clean ]; then
  docker exec "$name" find /data/versions/database-backup -type f -ctime "+$days" -delete
  exit
fi

. "$folder/storage/env"
network=${BINAS_NETWORK:-host}
admin() { docker exec -e ADMIN_ACCESS_KEY_ID="$ROOT_ACCESS_KEY" -e ADMIN_SECRET_ACCESS_KEY="$ROOT_SECRET_KEY" "$name" versitygw admin --allow-insecure --endpoint-url https://127.0.0.1:9000 "$@"; }
s3() { # method, path, file
  docker run --rm -i --network "$network" -v "$folder/storage/authority.pem:/authority.pem:ro" -e KEY="$ROOT_ACCESS_KEY:$ROOT_SECRET_KEY" curlimages/curl:8.17.0 \
    sh -c 'cat > /tmp/body; exec curl -sS --fail-with-body --cacert /authority.pem --aws-sigv4 aws:amz:us-east-1:s3 --user "$KEY" \
      -H "x-amz-content-sha256: $(sha256sum /tmp/body | cut -d" " -f1)" -X "$1" --data-binary @/tmp/body "$2"' \
    sh "$1" "https://$name:9000/$2"
}
for _ in $(seq 60); do admin list-users > /dev/null 2>&1 && break; sleep 1; done

mkdir -p "$folder/storage/given"
make_user() { # name, role
  admin create-user --access "$1" --secret "$2" --role "$3" > /dev/null
}
backup=$(openssl rand -hex 24)
audit=$(openssl rand -hex 24)
make_user database-backup "$backup" user
make_user audit-copy "$audit" userplus

s3 PUT database-backup < /dev/null
s3 PUT 'database-backup?versioning' <<< '<VersioningConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Status>Enabled</Status></VersioningConfiguration>'
s3 PUT 'database-backup?policy' <<JSON
{"Statement": [
  {"Effect": "Allow", "Principal": "database-backup", "Action": ["s3:ListBucket", "s3:ListBucketVersions", "s3:GetBucketLocation", "s3:ListBucketMultipartUploads"], "Resource": "arn:aws:s3:::database-backup"},
  {"Effect": "Allow", "Principal": "database-backup", "Action": ["s3:GetObject", "s3:GetObjectVersion", "s3:PutObject", "s3:DeleteObject", "s3:AbortMultipartUpload", "s3:ListMultipartUploadParts"], "Resource": "arn:aws:s3:::database-backup/*"}]}
JSON
printf '{"number": %s, "site": "%s", "endpoint": "%s:9000", "access_key": "database-backup", "secret_key": "%s"}\n' "$number" "$site" "$name" "$backup" > "$folder/storage/given/backup.json"
printf 'access_key=audit-copy\nsecret_key=%s\n' "$audit" > "$folder/storage/given/audit"
echo "$name is ready; the access is in $folder/storage/given"
