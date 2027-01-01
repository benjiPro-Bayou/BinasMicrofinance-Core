# What the running client program may do for one institution. It cannot open what
# the core or another program has closed.
path "database/creds/client-INSTITUTION-app"          { capabilities = ["read"] }
path "transit/decrypt/client-INSTITUTION-data"        { capabilities = ["update"] }
path "transit/datakey/plaintext/client-INSTITUTION-data" { capabilities = ["update"] }
path "secret/data/inside-INSTITUTION/core-client"     { capabilities = ["read"] }
