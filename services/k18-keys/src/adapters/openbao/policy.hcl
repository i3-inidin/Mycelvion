# What k18-keys may do in OpenBao, for a Transit engine that is mounted as "transit".

# Creates, reads and destroys keys. It cannot export a key or take a backup of one.
path "transit/keys/+" {
  capabilities = ["update", "read", "delete"]
}
path "transit/keys/+/config" {
  capabilities = ["update"]
}

path "transit/sign/+" {
  capabilities = ["update"]
}
# Without "create" Transit refuses a name that has no key. Otherwise it would make a new key.
path "transit/encrypt/+" {
  capabilities = ["update"]
}
path "transit/decrypt/+" {
  capabilities = ["update"]
}

# Looks after its own token.
path "auth/token/lookup-self" {
  capabilities = ["read"]
}
path "auth/token/renew-self" {
  capabilities = ["update"]
}
