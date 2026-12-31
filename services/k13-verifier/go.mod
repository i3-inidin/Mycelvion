module github.com/i3-inidin/Mycelvion/services/k13-verifier

go 1.27.0

// Only post-quantum TLS in this process (guideline 7.6).
godebug (
	tlsauth=pq
	tlskex=pq
)

require (
	github.com/i3-inidin/Mycelvion/libs/go-checkpoint v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-jose-pq v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-wire v0.0.0
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3
	github.com/transparency-dev/merkle v0.0.2
)

require (
	golang.org/x/mod v0.44.0 // indirect
	golang.org/x/text v0.14.0 // indirect
)

replace (
	github.com/i3-inidin/Mycelvion/libs/go-checkpoint => ../../libs/go-checkpoint
	github.com/i3-inidin/Mycelvion/libs/go-jose-pq => ../../libs/go-jose-pq
	github.com/i3-inidin/Mycelvion/libs/go-wire => ../../libs/go-wire
)
