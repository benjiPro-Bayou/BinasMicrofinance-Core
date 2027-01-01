# What the running partner program may do for one institution: read the secrets
# of partners. It cannot open what the core or the message program has closed.
path "database/creds/partner-INSTITUTION-app"          { capabilities = ["read"] }
path "transit/decrypt/partner-INSTITUTION-data"        { capabilities = ["update"] }
path "transit/datakey/plaintext/partner-INSTITUTION-data" { capabilities = ["update"] }
path "secret/data/partner-INSTITUTION/*"               { capabilities = ["read"] }
path "secret/data/inside-INSTITUTION/core-partner"     { capabilities = ["read"] }
