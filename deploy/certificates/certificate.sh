#!/usr/bin/env bash
# The certificates with which our own servers know each other.
#   certificate.sh authority <folder>                 once, on a computer without a network
#   certificate.sh request <folder of the machine>    on the machine: a key and a request for each part
#   certificate.sh sign <authority folder> <requests>    on that computer: a certificate for each request
#   certificate.sh use <folder of the machine> <requests>    on the machine: takes the certificates into use
# The file "certificates" in the folder of a machine names its parts, see
# deploy/live/plan.py. <requests> is a folder that travels between the two.
# The key of a server never leaves it. The key of the authority is never on a server. It is closed with
# a password: BINAS_AUTHORITY_PASSWORD, or the script asks for it.
set -euo pipefail
umask 077
what=${1:?authority, request, sign or use}
shift
password=()
[ -z "${BINAS_AUTHORITY_PASSWORD:-}" ] || password=(-passin env:BINAS_AUTHORITY_PASSWORD)
case $what in
  authority)
    folder=${1:?which folder}
    [ ! -e "$folder/authority.key" ] || { echo "$folder has an authority already" >&2; exit 1; }
    mkdir -p "$folder"
    openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-384 -aes-256-cbc ${password:+-pass env:BINAS_AUTHORITY_PASSWORD} -out "$folder/authority.key"
    openssl req -x509 -new -key "$folder/authority.key" "${password[@]}" -sha384 -days 3650 -subj "/CN=Binas Core servers" \
      -addext basicConstraints=critical,CA:TRUE,pathlen:0 -addext keyUsage=critical,keyCertSign,cRLSign -out "$folder/authority.pem"
    ;;
  request)
    folder=${1:?which machine}
    mkdir -p "$folder/requests"
    while read -r part names; do
      mkdir -p -m 755 "$folder/$part"
      # The key before stays in use until the new certificate is there.
      # shellcheck disable=SC2086
      openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:P-256 -noenc -subj "/CN=${names%% *}" \
        -addext "subjectAltName=$(printf 'DNS:%s,' $names | sed 's/,$//')" -keyout "$folder/$part/new.key" -out "$folder/requests/$part.request" 2> /dev/null
    done < "$folder/certificates"
    echo "take $folder/requests to the authority"
    ;;
  sign)
    folder=${1:?which authority}
    requests=${2:?which requests}
    for request in "$requests"/*.request; do
      # The person at the authority reads the names before the folder goes back.
      echo "$(basename "$request" .request):$(openssl req -in "$request" -noout -verify -text 2> /dev/null | grep -A1 'Alternative Name' | tail -1 | tr -s ' ')"
      # A little more than a year. An alert comes 30 days before the end.
      openssl x509 -req -in "$request" -CA "$folder/authority.pem" -CAkey "$folder/authority.key" "${password[@]}" -sha384 -days "${BINAS_CERTIFICATE_DAYS:-397}" \
        -copy_extensions copy -extfile <(printf 'basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=serverAuth,clientAuth\n') \
        -out "${request%.request}.pem" 2> /dev/null
    done
    cp "$folder/authority.pem" "$requests/authority"
    ;;
  use)
    folder=${1:?which machine}
    requests=${2:?where are the certificates}
    while read -r part _; do
      new=$requests/$part.pem
      cmp -s <(openssl x509 -in "$new" -noout -pubkey) <(openssl pkey -in "$folder/$part/new.key" -pubout) ||
        { echo "$part: this certificate is not for the key on this machine" >&2; exit 1; }
      openssl verify -CAfile "$requests/authority" "$new" > /dev/null
    done < "$folder/certificates"
    while read -r part _; do
      # The containers may read them; the folder above is closed for everybody else.
      install -m 644 "$folder/$part/new.key" "$folder/$part/server.key"
      install -m 644 "$requests/$part.pem" "$folder/$part/server.pem"
      cat "$folder/$part/server.pem" "$folder/$part/server.key" | install -m 644 /dev/stdin "$folder/$part/both.pem" # for HAProxy
      install -m 644 "$requests/authority" "$folder/$part/authority.pem"
      rm "$folder/$part/new.key"
    done < "$folder/certificates"
    ;;
  *)
    echo "$what is not known" >&2
    exit 1
    ;;
esac
