module github.com/i3-inidin/Mycelvion/libs/go-callctx

go 1.27.0

require (
	github.com/i3-inidin/Mycelvion/libs/go-contract v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-jose-pq v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-wire v0.0.0
)

require (
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	golang.org/x/text v0.14.0 // indirect
)

replace (
	github.com/i3-inidin/Mycelvion/libs/go-contract => ../go-contract
	github.com/i3-inidin/Mycelvion/libs/go-jose-pq => ../go-jose-pq
	github.com/i3-inidin/Mycelvion/libs/go-wire => ../go-wire
)
