#!/usr/bin/env bash
# One command of the Vault, with the access of the administrator of this copy
# or the one in VAULT_TOKEN.
#   look.sh <copy> <command…>      for example: look.sh dev policy list
set -euo pipefail
. "$(dirname "$0")/common.sh"
in_vault vault "${@:2}"
