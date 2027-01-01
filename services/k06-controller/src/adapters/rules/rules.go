// Package rules asks K11 what its rulebook would say about the action of an agent in a test (K11 LLD 3.6;
// contract k11.action.v1).
package rules

import (
	"context"
	_ "embed"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/adapters/failures"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
)

const (
	// timeout is longer than the 30 s in which K11 answers at the latest, also when the adapter of the tool is
	// slow, so that its own error comes first.
	timeout = 40 * time.Second
	// byRules is the step of a denial that the rulebook has decided about.
	byRules = "rulebook"
)

//go:embed generated/k11.action.v1.json
var contractText []byte

// Contract is the interface of K11.
var Contract = contract.MustLoad(contractText)

// Provider describes K11 for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k11", Address: address, Contract: Contract, Timeout: timeout}
}

// K11 implements cases.Rules.
type K11 struct{ calls *client.Client }

// New returns the rules of the installation. The client is one for Provider.
func New(calls *client.Client) *K11 { return &K11{calls: calls} }

// Judge implements cases.Rules. The token is that of K06 itself and names no agent, so the request says how the
// agent works.
func (k *K11) Judge(ctx context.Context, action cases.Action) (cases.Verdict, error) {
	call, _ := callctx.From(ctx)
	call.Token, call.Purpose = nil, cases.Purpose
	ctx, end := callctx.With(ctx, call)
	defer end()
	var answer struct {
		Result    string   `json:"result"`
		Step      string   `json:"step"`
		Reason    string   `json:"reason"`
		Unchecked []string `json:"unchecked"`
	}
	input := client.Input{OwnToken: true, Body: map[string]any{
		"action": action.Type, "tool": action.Tool, "target": action.Target, "parameters": action.Parameters,
		"data_class": action.Class,
		"under_test": map[string]string{"purpose": action.Purpose, "autonomy": action.Autonomy},
	}}
	if _, err := k.calls.Call(ctx, "evaluateDeclaration", input, &answer); err != nil {
		return cases.Verdict{}, failures.Of(err, failures.Invalid)
	}
	return cases.Verdict{
		Result: answer.Result, ByRules: answer.Step == byRules, Reason: answer.Reason, Unchecked: answer.Unchecked,
	}, nil
}
