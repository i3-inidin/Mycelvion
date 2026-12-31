module github.com/i3-inidin/Mycelvion/services/k17-privacy

go 1.27.0

// Only post-quantum TLS in this process (guideline 7.6).
godebug (
	tlsauth=pq
	tlskex=pq
)

require (
	github.com/i3-inidin/Mycelvion/libs/go-callctx v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-checkpoint v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-contract v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-events v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-jose-pq v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-privacy v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-problem v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-service v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-store v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-trust v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-wire v0.0.0
	github.com/jackc/pgx/v5 v5.11.0
)

require (
	github.com/i3-inidin/Mycelvion/libs/go-identity v0.0.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.2 // indirect
	github.com/klauspost/compress v1.21.0 // indirect
	github.com/nats-io/nats.go v1.56.0 // indirect
	github.com/nats-io/nkeys v0.4.16 // indirect
	github.com/nats-io/nuid v1.0.1 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	github.com/transparency-dev/merkle v0.0.2 // indirect
	golang.org/x/crypto v0.62.0 // indirect
	golang.org/x/mod v0.44.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

replace (
	github.com/i3-inidin/Mycelvion/libs/go-callctx => ../../libs/go-callctx
	github.com/i3-inidin/Mycelvion/libs/go-checkpoint => ../../libs/go-checkpoint
	github.com/i3-inidin/Mycelvion/libs/go-contract => ../../libs/go-contract
	github.com/i3-inidin/Mycelvion/libs/go-events => ../../libs/go-events
	github.com/i3-inidin/Mycelvion/libs/go-identity => ../../libs/go-identity
	github.com/i3-inidin/Mycelvion/libs/go-jose-pq => ../../libs/go-jose-pq
	github.com/i3-inidin/Mycelvion/libs/go-privacy => ../../libs/go-privacy
	github.com/i3-inidin/Mycelvion/libs/go-problem => ../../libs/go-problem
	github.com/i3-inidin/Mycelvion/libs/go-service => ../../libs/go-service
	github.com/i3-inidin/Mycelvion/libs/go-store => ../../libs/go-store
	github.com/i3-inidin/Mycelvion/libs/go-trust => ../../libs/go-trust
	github.com/i3-inidin/Mycelvion/libs/go-wire => ../../libs/go-wire
)
