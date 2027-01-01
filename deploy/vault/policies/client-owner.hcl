# For "migrate", "install" and "new-key", which run at a release and then end.
path "database/creds/client-INSTITUTION-owner"        { capabilities = ["read"] }
path "transit/datakey/plaintext/client-INSTITUTION-data" { capabilities = ["update"] }
