// Package gateway asks K10 for its models, lets a single model answer, and hands in results (contract
// k10.model.v1).
package gateway

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-quality-runner/src/domain/measuring"
)

const (
	// timeout is longer than every limit of the gateway (K10 LLD 3.4), which then ends a call itself and
	// says why.
	timeout = 4 * time.Minute
	// purpose is that of everything about the catalogue.
	purpose = "system.model-catalogue"
	// dataClass is that of all test sets: they are part of the product.
	dataClass = "public"
)

//go:embed generated/k10.model.v1.json
var modelContract []byte

// Contract is the interface of the gateway.
var Contract = contract.MustLoad(modelContract)

// Provider describes the gateway for a client.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k10", Address: address, Contract: Contract, Failure: "unavailable.provider", Timeout: timeout,
	}
}

// Gateway implements measuring.Gateway.
type Gateway struct {
	calls     *client.Client
	catalogue *problem.Catalogue
}

// New returns the gateway behind a client for Provider.
func New(calls *client.Client, catalogue *problem.Catalogue) *Gateway {
	return &Gateway{calls: calls, catalogue: catalogue}
}

// Models implements measuring.Gateway.
func (g *Gateway) Models(ctx context.Context) ([]measuring.Model, error) {
	ctx, end := callctx.With(ctx, callctx.NewCall(purpose))
	defer end()
	var models []measuring.Model
	if _, err := g.calls.Call(ctx, "listModels", client.Input{}, &models); err != nil {
		return nil, err
	}
	return models, nil
}

// message is one message to a model or of it.
type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// passage is a source for the answer.
type passage struct {
	Text string `json:"text"`
}

// request is a call for one model.
type request struct {
	Task      string    `json:"task"`
	DataClass string    `json:"data_class"`
	Routing   string    `json:"routing"`
	Messages  []message `json:"messages"`
	Context   []passage `json:"context,omitzero"`
}

// Ask implements measuring.Gateway. The gateway takes no other model for a call that names one; an
// answer of another one would be counted for the wrong model, so it is a fault.
func (g *Gateway) Ask(ctx context.Context, model string, question measuring.Question) (measuring.Answer, error) {
	asked := request{
		Task: question.Task, DataClass: dataClass, Routing: "fixed:" + model,
		Messages: []message{{"system", question.Instructions}, {"user", question.Text}},
	}
	for _, each := range question.Passages {
		asked.Context = append(asked.Context, passage{each})
	}
	var answer struct {
		Model  string    `json:"model"`
		Output []message `json:"output"`
		Finish string    `json:"finish_reason"`
	}
	if _, err := g.calls.Call(ctx, "generate", client.Input{Body: asked}, &answer); err != nil {
		return measuring.Answer{}, err
	}
	if answer.Model != model {
		return measuring.Answer{}, g.catalogue.New("internal.bad_response",
			problem.WithCause(fmt.Errorf("%s answered instead of %s", answer.Model, model)))
	}
	parts := make([]string, len(answer.Output))
	for index, each := range answer.Output {
		parts[index] = each.Content
	}
	return measuring.Answer{Text: strings.Join(parts, "\n"), Finish: answer.Finish}, nil
}

// Record implements measuring.Gateway. It stays in the run of the questions, so that the entry about
// the result and those about the calls behind it are found together.
func (g *Gateway) Record(ctx context.Context, model string, result measuring.Result) error {
	call, inRun := callctx.From(ctx)
	if !inRun {
		return g.catalogue.New("internal.unexpected", problem.WithCause(errors.New("a result without its run")))
	}
	call.Purpose = purpose
	ctx, end := callctx.With(ctx, call)
	defer end()
	_, err := g.calls.Call(ctx, "recordQuality", client.Input{
		Path:   map[string]string{"model": model},
		Header: http.Header{"Idempotency-Key": {string(wire.NewID())}},
		Body:   result,
	}, nil)
	return err
}
