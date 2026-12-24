# For "migrate", "install" and "new-key", which run at a release and then end.
path "database/creds/core-INSTITUTION-owner"        { capabilities = ["read"] }
path "transit/datakey/plaintext/core-INSTITUTION-data" { capabilities = ["update"] }
