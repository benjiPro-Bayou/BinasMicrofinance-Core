# What the running report program may do for one institution: read the database
# of the core through its own views, and open the door to the core. It has no
# key for personal data.
path "database/creds/report-INSTITUTION-app"      { capabilities = ["read"] }
path "secret/data/inside-INSTITUTION/core-report" { capabilities = ["read"] }
