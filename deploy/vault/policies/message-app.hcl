# What the running message program may do for one institution. It cannot open
# what the core has closed, and it has no way to the audit trail of the core.
path "database/creds/message-INSTITUTION-app"          { capabilities = ["read"] }
path "transit/decrypt/message-INSTITUTION-data"        { capabilities = ["update"] }
path "transit/datakey/plaintext/message-INSTITUTION-data" { capabilities = ["update"] }
path "secret/data/message-INSTITUTION/*"               { capabilities = ["read"] }
path "secret/data/inside-INSTITUTION/core-message"     { capabilities = ["read"] }
