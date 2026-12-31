module github.com/i3-inidin/Mycelvion/libs/go-connector

go 1.27.0

// Only post-quantum TLS in this process (guideline 7.6).
godebug (
	tlsauth=pq
	tlskex=pq
)

require (
	github.com/i3-inidin/Mycelvion/libs/go-callctx v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-contract v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-problem v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-service v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-trust v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-wire v0.0.0
)

require (
	github.com/i3-inidin/Mycelvion/libs/go-identity v0.0.0 // indirect
	github.com/i3-inidin/Mycelvion/libs/go-jose-pq v0.0.0 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	golang.org/x/text v0.45.0 // indirect
)

replace (
	github.com/i3-inidin/Mycelvion/libs/go-callctx => ../go-callctx
	github.com/i3-inidin/Mycelvion/libs/go-contract => ../go-contract
	github.com/i3-inidin/Mycelvion/libs/go-identity => ../go-identity
	github.com/i3-inidin/Mycelvion/libs/go-jose-pq => ../go-jose-pq
	github.com/i3-inidin/Mycelvion/libs/go-problem => ../go-problem
	github.com/i3-inidin/Mycelvion/libs/go-service => ../go-service
	github.com/i3-inidin/Mycelvion/libs/go-trust => ../go-trust
	github.com/i3-inidin/Mycelvion/libs/go-wire => ../go-wire
)
