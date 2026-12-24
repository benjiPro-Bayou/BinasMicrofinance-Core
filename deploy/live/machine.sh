#!/usr/bin/env bash
# Docker compose for one machine of the live system.
#   machine.sh <folder of the machine> <command of docker compose…>
# The folder, for example /etc/binas, holds the file "env" and one folder with
# settings and certificates for each part. In env, BINAS_PARTS names the parts
# that run here: database, decider, vault, storage, programs, watch, monitor.
set -euo pipefail
folder=$(cd "${1:?which folder}" && pwd)
shift
here=$(cd "$(dirname "$0")" && pwd)
parts=$(sed -n 's/^BINAS_PARTS=//p' "$folder/env" | tr -d '"')
for part in ${BINAS_PART:-$parts}; do
  files=(-f "$here/$part.yaml")
  # Only for the tests, where all machines are containers on one computer.
  if [ -n "${BINAS_OVERRIDE:-}" ] && [ -e "$BINAS_OVERRIDE/$part.yaml" ]; then files+=(-f "$BINAS_OVERRIDE/$part.yaml"); fi
  BINAS_SETTINGS=$folder docker compose --project-name "${BINAS_MACHINE:-binas}-$part" --env-file "$folder/env" "${files[@]}" "$@"
done
