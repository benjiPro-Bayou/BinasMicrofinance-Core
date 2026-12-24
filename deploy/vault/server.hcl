# The Vault of a dev, test or training copy. It is reached only inside the
# Docker network. Live runs three Vaults with certificates, see README.md.
ui            = false
disable_mlock = true # the storage is on disk, so nothing is gained by it
api_addr      = "http://vault:8200"
cluster_addr  = "https://vault:8201"

storage "raft" {
  path    = "/vault/file"
  node_id = "vault-1"
}
listener "tcp" {
  address     = "0.0.0.0:8200"
  tls_disable = true
}
