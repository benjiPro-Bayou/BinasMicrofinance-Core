# For "migrate", "install" and "new-key", which run at a release and then end.
path "database/creds/partner-INSTITUTION-owner"        { capabilities = ["read"] }
path "transit/datakey/plaintext/partner-INSTITUTION-data" { capabilities = ["update"] }
