// Package models lets a model of K10 answer the agent of a test (K06 LLD 3.1; contract k10.model.v1).
package models

import (
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"math"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/adapters/failures"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

const (
	// timeout is a little more than K10 gives a whole call (K10 LLD 3.4), so that its own answer comes first.
	timeout = 130 * time.Second
	// purpose is the one for models in the tests of agents (K03 LLD 6), and class that of all their data: it is
	// made up, whatever the agent has to take it for.
	purpose = "agent-test"
	class   = "internal"
	// cent is a cent in the unit of session.Cost.
	cent = 10_000
)

//go:embed generated/k10.model.v1.json
var contractText []byte

// Contract is the interface of K10.
var Contract = contract.MustLoad(contractText)

// Provider describes K10 for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k10", Address: address, Contract: Contract, Timeout: timeout}
}

// K10 implements cases.Models.
type K10 struct{ calls *client.Client }

// New returns the models of the installation. The client is one for Provider.
func New(calls *client.Client) *K10 { return &K10{calls: calls} }

// Generate implements cases.Models. Nobody is behind the call, so it goes out on the account of K06.
func (k *K10) Generate(ctx context.Context, model string, request jsontext.Value) (cases.Generated, error) {
	var body map[string]jsontext.Value
	if err := json.Unmarshal(request, &body); err != nil {
		return cases.Generated{}, fmt.Errorf("request for a model: %w", err)
	}
	order, err := ordered(body, model)
	if err != nil {
		return cases.Generated{}, err
	}
	call, _ := callctx.From(ctx)
	call.Token, call.Purpose = nil, purpose
	ctx, end := callctx.With(ctx, call)
	defer end()
	var answer jsontext.Value
	if _, err = k.calls.Call(ctx, "generate", client.Input{Body: order}, &answer); err != nil {
		return cases.Generated{}, failures.Of(err, failures.Invalid)
	}
	var said struct {
		Model string `json:"model"`
		Usage struct {
			Cents float64 `json:"cost_cents"`
		} `json:"usage"`
	}
	if err = json.Unmarshal(answer, &said); err != nil {
		return cases.Generated{}, fmt.Errorf("answer of k10: %w", err)
	}
	if said.Model != model {
		// The answer of another model would count for the wrong one.
		return cases.Generated{}, fmt.Errorf("%s has answered instead of %s", said.Model, model)
	}
	return cases.Generated{Answer: answer, Cost: session.Cost(math.Ceil(said.Usage.Cents * cent))}, nil
}

// ordered returns the request of the agent with what it does not decide. The answer comes in one piece.
func ordered(body map[string]jsontext.Value, model string) (map[string]jsontext.Value, error) {
	routing, err := json.Marshal("fixed:" + model)
	if err != nil {
		return nil, fmt.Errorf("name of a model: %w", err)
	}
	order := maps.Clone(body)
	delete(order, "stream")
	order["routing"], order["data_class"] = routing, jsontext.Value(`"`+class+`"`)
	return order, nil
}
