# For the people who run the machines and those who hold a part of the key: a new access for a server that starts.
# It works only from the machines with programs, so it is of no use to the
# person who makes it. They see no secret and no key.
path "auth/approle/role/+/role-id"           { capabilities = ["read"] }
path "auth/approle/role/+/secret-id"         { capabilities = ["update"] }
path "auth/approle/role/+/secret-id/destroy" { capabilities = ["update"] }
path "auth/userpass/users/{{identity.entity.aliases.OPERATORS.name}}/password" { capabilities = ["update"] }
# Three people with a part of the key make a new administrator together. Without
# their parts, these paths give nothing.
path "sys/generate-root/attempt"             { capabilities = ["read", "update", "delete", "sudo"] }
path "sys/generate-root/update"              { capabilities = ["update", "sudo"] }
path "sys/storage/raft/configuration"        { capabilities = ["read"] }
