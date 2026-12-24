# What the running core program may do for one institution. Nothing else in the
# Vault can be seen with it, not even that it exists.
path "database/creds/core-INSTITUTION-app"          { capabilities = ["read"] }
path "transit/decrypt/core-INSTITUTION-data"        { capabilities = ["update"] }
path "transit/datakey/plaintext/core-INSTITUTION-data" { capabilities = ["update"] }
path "transit/sign/core-INSTITUTION-audit"          { capabilities = ["update"] }
path "transit/keys/core-INSTITUTION-audit"          { capabilities = ["read"] }
path "secret/data/core-INSTITUTION/*"               { capabilities = ["read"] }
path "secret/data/inside-INSTITUTION/core-message"  { capabilities = ["read"] }
path "secret/data/inside-INSTITUTION/core-report"   { capabilities = ["read"] }
