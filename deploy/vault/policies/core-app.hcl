# What the running core program may do for one institution. Nothing else in the
# Vault can be seen with it, not even that it exists.
path "database/creds/core-INSTITUTION-app"          { capabilities = ["read"] }
path "transit/decrypt/core-INSTITUTION-data"        { capabilities = ["update"] }
path "transit/datakey/plaintext/core-INSTITUTION-data" { capabilities = ["update"] }
path "transit/sign/core-INSTITUTION-audit"          { capabilities = ["update"] }
path "transit/keys/core-INSTITUTION-audit"          { capabilities = ["read"] }
path "secret/data/core-INSTITUTION/*"               { capabilities = ["create", "read"] }

# For the screen "Secrets vault". A new value goes to a new place: the core can
# neither read what belongs to the message and the partner program nor write over anything.
path "secret/data/message-INSTITUTION/*"            { capabilities = ["create"] }
path "secret/data/partner-INSTITUTION/*"            { capabilities = ["create"] }
path "secret/metadata/core-INSTITUTION/*"           { capabilities = ["read", "delete"] }
path "secret/metadata/message-INSTITUTION/*"        { capabilities = ["read", "delete"] }
path "secret/metadata/partner-INSTITUTION/*"        { capabilities = ["read", "delete"] }
path "secret/data/inside-INSTITUTION/core-message"  { capabilities = ["read", "update"] }
path "secret/data/inside-INSTITUTION/core-report"   { capabilities = ["read", "update"] }
path "secret/data/inside-INSTITUTION/core-partner"  { capabilities = ["read", "update"] }
path "secret/data/inside-INSTITUTION/core-client"   { capabilities = ["read", "update"] }
path "secret/metadata/inside-INSTITUTION/*"         { capabilities = ["read"] }
path "transit/keys/core-INSTITUTION-data"           { capabilities = ["read"] }
path "transit/keys/message-INSTITUTION-data"        { capabilities = ["read"] }
path "transit/keys/partner-INSTITUTION-data"        { capabilities = ["read"] }
path "transit/keys/core-INSTITUTION-data/rotate"    { capabilities = ["update"] }
path "transit/keys/core-INSTITUTION-audit/rotate"   { capabilities = ["update"] }
path "transit/keys/message-INSTITUTION-data/rotate" { capabilities = ["update"] }
path "transit/keys/partner-INSTITUTION-data/rotate" { capabilities = ["update"] }

# Who may do what, and when the last backup was made. Read only.
path "sys/policies/acl/core-INSTITUTION-app"        { capabilities = ["read"] }
path "sys/policies/acl/message-INSTITUTION-app"     { capabilities = ["read"] }
path "sys/policies/acl/report-INSTITUTION-app"      { capabilities = ["read"] }
path "sys/policies/acl/partner-INSTITUTION-app"     { capabilities = ["read"] }
path "auth/approle/role/core-INSTITUTION-app"       { capabilities = ["read"] }
path "auth/approle/role/message-INSTITUTION-app"    { capabilities = ["read"] }
path "auth/approle/role/report-INSTITUTION-app"     { capabilities = ["read"] }
path "auth/approle/role/partner-INSTITUTION-app"    { capabilities = ["read"] }
path "secret/data/system/vault-backup"              { capabilities = ["read"] }
