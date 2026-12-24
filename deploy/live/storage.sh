#!/usr/bin/env bash
# Prepares the storage of one site, on its machine, after its first start.
#   storage.sh <folder of the machine>
# It makes three users and writes their access into <folder>/storage/given:
#   backup.json   for the machines with a database of BOTH sites (database/backup.json)
#   audit         for the Vault: the copies of the audit trail
#   files         for the Vault: photos and papers
# "audit" and "files" are the same at both storages, so that they also work
# after a change of the site: copy these two files of the first storage to the
# same place on the second one before you run this there.
# The users for backups and for files can save and remove files, but every older
# version of a file stays for 30 days ("clean" removes them after that). So
# somebody who holds a server cannot destroy the backups or the papers.
# Run it again when there is a new institution. What is there stays.
#   storage.sh <folder of the machine> clean    once a day, from the clock of the machine
set -euo pipefail
umask 077
folder=$(cd "${1:?which folder}" && pwd)
setting() { sed -n "s/^$1=\"\(.*\)\"/\1/p" "$folder/env"; }
name=$(setting STORAGE_NAME)
number=${name#storage-}
number=${number%%.*}
site=$(setting BINAS_SITE)
days=${BINAS_KEEP_VERSIONS_DAYS:-30}

if [ "${2:-}" = clean ]; then
  docker exec "$name" sh -c 'for old in /data/versions/database-backup /data/versions/core-*-files; do
    [ ! -d "$old" ] || find "$old" -type f -ctime "+$0" -delete; done' "$days"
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
users=$(admin list-users)

given=$folder/storage/given
mkdir -p "$given"
make_user() { # name, role, file with its access
  if [ ! -e "$given/$3" ]; then
    printf 'access_key=%s\nsecret_key=%s\n' "$1" "$(openssl rand -hex 24)" > "$given/$3"
  fi
  grep -qw -- "$1" <<< "$users" || admin create-user --access "$1" --secret "$(sed -n 's/^secret_key=//p' "$given/$3")" --role "$2" > /dev/null
}
# A bucket that keeps older versions, and one user who cannot remove those.
make_bucket() { # name, user
  s3 GET "$1?versioning" < /dev/null > /dev/null 2>&1 || s3 PUT "$1" < /dev/null
  s3 PUT "$1?versioning" <<< '<VersioningConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Status>Enabled</Status></VersioningConfiguration>'
  s3 PUT "$1?policy" <<JSON
{"Statement": [
  {"Effect": "Allow", "Principal": "$2", "Action": ["s3:ListBucket", "s3:ListBucketVersions", "s3:GetBucketLocation", "s3:ListBucketMultipartUploads"], "Resource": "arn:aws:s3:::$1"},
  {"Effect": "Allow", "Principal": "$2", "Action": ["s3:GetObject", "s3:GetObjectVersion", "s3:PutObject", "s3:DeleteObject", "s3:AbortMultipartUpload", "s3:ListMultipartUploadParts"], "Resource": "arn:aws:s3:::$1/*"}]}
JSON
}
make_user database-backup user backup
make_user audit-copy userplus audit
make_user files user files

make_bucket database-backup database-backup
for code in $(setting BINAS_INSTITUTIONS); do
  make_bucket "core-$code-files" files
done
printf '{"number": %s, "site": "%s", "endpoint": "%s:9000", "access_key": "database-backup", "secret_key": "%s"}\n' "$number" "$site" "$name" \
  "$(sed -n 's/^secret_key=//p' "$given/backup")" > "$given/backup.json"
echo "$name is ready; the access is in $given"
