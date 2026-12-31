module github.com/i3-inidin/Mycelvion/services/k07-workflow

go 1.27.0

// Only post-quantum TLS in this process (guideline 7.6).
godebug (
	tlsauth=pq
	tlskex=pq
)

require (
	cel.dev/cel-go v0.33.5
	github.com/i3-inidin/Mycelvion/libs/go-contract v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-events v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-identity v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-problem v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-service v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-trust v0.0.0
	github.com/i3-inidin/Mycelvion/libs/go-wire v0.0.0
	go.temporal.io/api v1.64.4
	go.temporal.io/sdk v1.53.0
	go.yaml.in/yaml/v3 v3.0.4
	google.golang.org/grpc v1.83.2
	google.golang.org/protobuf v1.36.11
)

require (
	cel.dev/expr v0.25.2 // indirect
	github.com/antlr4-go/antlr/v4 v4.13.1 // indirect
	github.com/davecgh/go-spew v1.1.1 // indirect
	github.com/facebookgo/clock v0.0.0-20150410010913-600d898af40a // indirect
	github.com/gogo/protobuf v1.3.2 // indirect
	github.com/golang/mock v1.6.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/grpc-ecosystem/go-grpc-middleware/v2 v2.3.2 // indirect
	github.com/grpc-ecosystem/grpc-gateway/v2 v2.29.0 // indirect
	github.com/i3-inidin/Mycelvion/libs/go-callctx v0.0.0 // indirect
	github.com/i3-inidin/Mycelvion/libs/go-jose-pq v0.0.0 // indirect
	github.com/klauspost/compress v1.21.0 // indirect
	github.com/nats-io/nats.go v1.56.0 // indirect
	github.com/nats-io/nkeys v0.4.16 // indirect
	github.com/nats-io/nuid v1.0.1 // indirect
	github.com/nexus-rpc/nexus-proto-annotations v0.1.1-0.20260629224650-76486e7cc189 // indirect; v0.1.0 with its licence
	github.com/nexus-rpc/sdk-go v0.8.0 // indirect
	github.com/pmezard/go-difflib v1.0.0 // indirect
	github.com/robfig/cron v1.2.0 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	github.com/stretchr/objx v0.5.2 // indirect
	github.com/stretchr/testify v1.10.0 // indirect
	golang.org/x/crypto v0.62.0 // indirect
	golang.org/x/exp v0.0.0-20240823005443-9b4947da3948 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	golang.org/x/time v0.3.0 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20260526163538-3dc84a4a5aaa // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260526163538-3dc84a4a5aaa // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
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
