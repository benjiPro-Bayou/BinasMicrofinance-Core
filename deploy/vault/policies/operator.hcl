# For the people who run the machines: a new access for a server that starts.
# It works only from the machines with programs, so it is of no use to the
# person who makes it. They see no secret and no key.
path "auth/approle/role/+/role-id"           { capabilities = ["read"] }
path "auth/approle/role/+/secret-id"         { capabilities = ["update"] }
path "auth/approle/role/+/secret-id/destroy" { capabilities = ["update"] }
path "auth/userpass/users/{{identity.entity.aliases.OPERATORS.name}}/password" { capabilities = ["update"] }
path "sys/storage/raft/configuration"        { capabilities = ["read"] }
