module github.com/i3-inidin/Mycelvion/services/k14-halt

go 1.27.0

// Only post-quantum TLS in this process (guideline 7.6).
godebug (
	tlsauth=pq
	tlskex=pq
)

require (
	github.com/hashicorp/go-hclog v1.6.3
	github.com/hashicorp/raft v1.8.0
	github.com/hashicorp/raft-boltdb/v2 v2.4.2
	github.com/i3-inidin/Mycelvion/libs/go-callctx v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-contract v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-events v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-identity v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-jose-pq v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-problem v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-service v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-trust v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-wire v0.0.0
	go.etcd.io/bbolt v1.5.1
)

require (
	github.com/boltdb/bolt v1.3.1 // indirect
	github.com/fatih/color v1.19.0 // indirect
	github.com/hashicorp/go-immutable-radix v1.3.1 // indirect
	github.com/hashicorp/go-metrics v0.7.0 // indirect
	github.com/hashicorp/go-msgpack/v2 v2.1.5 // indirect
	github.com/hashicorp/golang-lru v1.0.2 // indirect
	github.com/klauspost/compress v1.21.0 // indirect
	github.com/mattn/go-colorable v0.1.15 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/nats-io/nats.go v1.56.0 // indirect
	github.com/nats-io/nkeys v0.4.16 // indirect
	github.com/nats-io/nuid v1.0.1 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	golang.org/x/crypto v0.62.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

replace (
	github.com/i3-inidin/Mycelvion/libs/go-callctx => ../../libs/go-callctx
	github.com/i3-inidin/Mycelvion/libs/go-contract => ../../libs/go-contract
	github.com/i3-inidin/Mycelvion/libs/go-events => ../../libs/go-events
	github.com/i3-inidin/Mycelvion/libs/go-identity => ../../libs/go-identity
	github.com/i3-inidin/Mycelvion/libs/go-jose-pq => ../../libs/go-jose-pq
	github.com/i3-inidin/Mycelvion/libs/go-problem => ../../libs/go-problem
	github.com/i3-inidin/Mycelvion/libs/go-service => ../../libs/go-service
	github.com/i3-inidin/Mycelvion/libs/go-trust => ../../libs/go-trust
	github.com/i3-inidin/Mycelvion/libs/go-wire => ../../libs/go-wire
)
