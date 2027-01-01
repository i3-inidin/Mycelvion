// Package simulator asks K08 what a tool returns in a test (K08 LLD 4; contract k08.builder.v1).
package simulator

import (
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/adapters/failures"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
)

const (
	// timeout is longer than K08 looks for a test that it does not know yet.
	timeout = 15 * time.Second
	// missing is the reason of a call for which the case has no response. Only this one is the fault of the
	// agent: K08 may also not know the test, or the tool.
	missing = "invalid.no_response"
)

//go:embed generated/k08.builder.v1.json
var contractText []byte

// Contract is the interface of K08.
var Contract = contract.MustLoad(contractText)

// Provider describes K08 for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k08", Address: address, Contract: Contract, Timeout: timeout}
}

// K08 implements cases.Simulator.
type K08 struct{ calls *client.Client }

// New returns the simulator of the installation. The client is one for Provider.
func New(calls *client.Client) *K08 { return &K08{calls: calls} }

// Use implements cases.Simulator.
func (k *K08) Use(
	ctx context.Context, test wire.ID, tool, operation string, arguments jsontext.Value,
) (cases.Simulated, error) {
	call, _ := callctx.From(ctx)
	call.Token, call.Purpose = nil, cases.Purpose
	ctx, end := callctx.With(ctx, call)
	defer end()
	var answer struct {
		Call     wire.ID        `json:"call"`
		Response jsontext.Value `json:"response"`
		Class    string         `json:"data_class"`
		Trust    string         `json:"trust"`
	}
	input := client.Input{Body: map[string]any{
		"test": test, "tool": tool, "operation": operation, "arguments": arguments,
	}}
	if _, err := k.calls.Call(ctx, "callSimulatedTool", input, &answer); err != nil {
		return cases.Simulated{}, failures.Of(err, func(reason string) bool { return reason == missing })
	}
	return cases.Simulated{
		Call: answer.Call, Response: answer.Response, Class: answer.Class, Trust: answer.Trust,
	}, nil
}
