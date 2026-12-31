// Package carrier hands decided calls to k10-adapter, the only unit that calls providers (K10 LLD 1.1;
// contract k10.provider.v1).
package carrier

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

const (
	workload = "k10-adapter"
	purpose  = "system.model-call"
	// timeout is longer than the longest call that the gateway allows: its own limits say what a
	// provider did not do in time (K10 LLD 3.4), and this one says only that the adapter hangs.
	timeout = 185 * time.Second
	// silence is how long the adapter may say nothing during an answer: it shows every 5 seconds that
	// it is still there, whatever the provider does.
	silence = 15 * time.Second
)

// errDone ends a stream after its last event.
var errDone = errors.New("the answer is complete")

var (
	//go:embed generated/k10.provider.v1.json
	contractText []byte

	// Contract is the interface of the adapter.
	Contract = contract.MustLoad(contractText)
)

// Provider describes the adapter for a client. Without it nobody can call a provider.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: workload, Address: address, Contract: Contract, Failure: "unavailable.providers", Timeout: timeout,
	}
}

// Carrier implements calls.Carrier.
type Carrier struct {
	calls    *client.Client
	problems *problem.Catalogue
}

// New returns the way to the adapter. The client is one for Provider.
func New(calls *client.Client, problems *problem.Catalogue) *Carrier {
	return &Carrier{calls, problems}
}

// target says where a call goes (Target in the contract).
type target struct {
	Provider      string `json:"provider"`
	Family        string `json:"family"`
	Endpoint      string `json:"endpoint"`
	Program       string `json:"program,omitzero"`
	CredentialRef string `json:"credential_ref,omitzero"`
	Model         string `json:"model"`
}

// to returns the target for a model of the catalogue. Without a name of its own at the provider a model
// has its ID there.
func to(offer routing.Offer) target {
	return target{
		Provider: offer.Provider.ID, Family: offer.Provider.Family, Endpoint: offer.Provider.Endpoint,
		Program: offer.Provider.Program, CredentialRef: offer.Provider.CredentialRef,
		Model: cmp.Or(offer.Model.ProviderModel, offer.Model.ID),
	}
}

// Generate implements calls.Carrier.
func (c *Carrier) Generate(
	ctx context.Context, offer routing.Offer, question calls.Question, take func(calls.Part) error,
) (calls.End, error) {
	const operation = "generateAt"
	ctx, cancel := onOwnAccount(ctx)
	defer cancel()
	body := struct {
		Target target `json:"target"`
		calls.Question
	}{to(offer), question}
	var end calls.End
	err := c.calls.Watch(ctx, operation, client.Input{Body: body}, silence, func(name string, data []byte) error {
		switch name {
		case "delta":
			var next struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal(data, &next); err != nil {
				return err
			}
			return take(calls.Part{Text: next.Text})
		case "tool_call":
			var next calls.ToolCall
			if err := json.Unmarshal(data, &next); err != nil {
				return err
			}
			return take(calls.Part{ToolCall: &next})
		case "done":
			return cmp.Or(json.Unmarshal(data, &end), errDone)
		}
		return nil
	})
	if errors.Is(err, errDone) {
		return end, nil
	}
	return calls.End{}, c.failure(operation, err)
}

// Embed implements calls.Carrier.
func (c *Carrier) Embed(ctx context.Context, offer routing.Offer, texts []string) (calls.Vectors, error) {
	const operation = "embedAt"
	ctx, cancel := onOwnAccount(ctx)
	defer cancel()
	body := struct {
		Target target   `json:"target"`
		Inputs []string `json:"inputs"`
	}{to(offer), texts}
	var answer struct {
		Vectors [][]float32   `json:"vectors"`
		Tokens  *calls.Tokens `json:"tokens"`
	}
	if _, err := c.calls.Call(ctx, operation, client.Input{Body: body}, &answer); err != nil {
		return calls.Vectors{}, c.failure(operation, err)
	}
	if len(answer.Vectors) != len(texts) {
		return calls.Vectors{}, c.problems.New("internal.bad_response", problem.WithCause(
			fmt.Errorf("%s gave %d vectors for %d texts", workload, len(answer.Vectors), len(texts))))
	}
	return calls.Vectors(answer), nil
}

// Rerank implements calls.Carrier.
func (c *Carrier) Rerank(
	ctx context.Context, offer routing.Offer, wanted calls.Reranking,
) (calls.Scores, error) {
	const operation = "rerankAt"
	ctx, cancel := onOwnAccount(ctx)
	defer cancel()
	body := struct {
		Target target `json:"target"`
		calls.Reranking
	}{to(offer), wanted}
	var answer struct {
		Scores []float64     `json:"scores"`
		Tokens *calls.Tokens `json:"tokens"`
	}
	if _, err := c.calls.Call(ctx, operation, client.Input{Body: body}, &answer); err != nil {
		return calls.Scores{}, c.failure(operation, err)
	}
	if len(answer.Scores) != len(wanted.Documents) {
		return calls.Scores{}, c.problems.New("internal.bad_response", problem.WithCause(
			fmt.Errorf("%s gave %d scores for %d documents", workload, len(answer.Scores), len(wanted.Documents))))
	}
	return calls.Scores(answer), nil
}

// failure returns why a call failed in the words of the adapter, which has the same codes as the
// gateway. Without an answer of the adapter it stays what the client made of it. A refusal that is not
// about the model or its provider is a fault between the two units, and none of the caller.
func (c *Carrier) failure(operation string, err error) error {
	received, answered := client.Received(err)
	if !answered {
		return err
	}
	reason := strings.TrimPrefix(received.Code, c.problems.Component()+".")
	refused := received.Class == problem.Invalid || received.Class == problem.Forbidden
	if refused && reason != "invalid.model_input" && reason != "forbidden.provider_host" {
		reason = "internal.unexpected"
	}
	return c.problems.New(reason, problem.Via(workload, operation, received),
		problem.WithRetryAfter(received.RetryAfter))
}

// onOwnAccount returns the context of a call to the adapter. Who asks and for what purpose stays here.
func onOwnAccount(ctx context.Context) (context.Context, context.CancelFunc) {
	call, _ := callctx.From(ctx)
	call.Purpose, call.Token = purpose, nil
	return callctx.With(ctx, call)
}
