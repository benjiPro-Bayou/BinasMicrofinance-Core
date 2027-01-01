# For the machine that takes the backup of the Vault. The file is closed with
# the key of the Vault, so it is worth nothing without three of the five people.
path "sys/storage/raft/snapshot" { capabilities = ["read"] }
path "secret/data/system/vault-backup" { capabilities = ["create", "update"] }
