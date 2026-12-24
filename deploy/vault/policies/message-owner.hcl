# For "migrate", "install" and "new-key", which run at a release and then end.
path "database/creds/message-INSTITUTION-owner"        { capabilities = ["read"] }
path "transit/datakey/plaintext/message-INSTITUTION-data" { capabilities = ["update"] }
