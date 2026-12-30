// Package models gives orders to language models through K10 (contract k10.model.v1). K05 never calls a
// provider itself. Every call carries the token of the person.
package models

import (
	"context"
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/failures"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/models"
)

const (
	operation = "generate"
	// finished is how an answer ends that the model has completed.
	finished = "stop"
	// silence is three times the pause between two signs of life from K10 (K10 LLD 3.4).
	silence = 15 * time.Second
)

//go:embed generated/k10.model.v1.json
var contractText []byte

// Contract is the interface of K10.
var Contract = contract.MustLoad(contractText)

var (
	// errDone ends a stream that is complete.
	errDone = errors.New("the answer is complete")
	// errTool says that a model proposes a call. It never gets a tool from K05.
	errTool = errors.New("the model proposes a call without having a tool")
	errKind = errors.New("the answer is not a text")
)

// Provider describes K10 for a client.
func Provider(address string) client.Provider {
	return client.Provider{Workload: "k10", Address: address, Contract: Contract, Timeout: failures.Patience}
}

// Gateway is K10. It implements the interface of the domain.
type Gateway struct{ calls *client.Client }

// New returns K10 behind a client for Provider.
func New(calls *client.Client) *Gateway { return &Gateway{calls} }

// order is GenerationRequest in the contract.
type order struct {
	Task     models.Task `json:"task"`
	Class    string      `json:"data_class"`
	Messages []message   `json:"messages"`
	Context  []passage   `json:"context,omitempty"`
	Tokens   int         `json:"max_output_tokens,omitzero"`
	Stream   bool        `json:"stream,omitzero"`
	Format   format      `json:"response_format"`
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type passage struct {
	Text     string           `json:"text"`
	Passage  wire.ID          `json:"passage,omitzero"`
	Evidence wire.EvidenceRef `json:"evidence,omitzero"`
}

type format struct {
	Type   string         `json:"type"`
	Schema jsontext.Value `json:"schema"`
}

// write puts every text of an order in its place: only the constant of the program is an instruction, the
// words of the person are the last message, and everything else is context (K05 LLD 2.2).
func write(wish models.Order) (*order, error) {
	request, err := json.Marshal(wish.Request, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("write the request: %w", err)
	}
	made := &order{
		Task: wish.Task, Class: wish.Class, Tokens: wish.Tokens, Format: format{"json_schema", wish.Form.Schema()},
		Messages: []message{{"system", string(wish.Instruction)}, {"user", string(request)}},
	}
	for _, each := range wish.Material {
		made.Context = append(made.Context, passage(each))
	}
	return made, nil
}

// Ask implements the interface of the domain.
func (g *Gateway) Ask(ctx context.Context, wish models.Order, into any) error {
	body, err := write(wish)
	if err != nil {
		return err
	}
	var result struct {
		Output []struct {
			Content jsontext.Value `json:"content"`
		} `json:"output"`
		Finish string `json:"finish_reason"`
	}
	if _, err := g.calls.Call(ctx, operation, client.Input{Body: body}, &result); err != nil {
		return meaning(err)
	}
	var text strings.Builder
	for _, each := range result.Output {
		if err := read(each.Content, &text); err != nil {
			return broken(err)
		}
	}
	if err := complete(result.Finish); err != nil {
		return broken(err)
	}
	if err := wish.Form.Check("answer of the model", []byte(text.String())); err != nil {
		return broken(err)
	}
	if err := json.Unmarshal([]byte(text.String()), into); err != nil {
		return broken(err)
	}
	return nil
}

// Listen implements the interface of the domain.
func (g *Gateway) Listen(ctx context.Context, wish models.Order, take func(text string) error) error {
	body, err := write(wish)
	if err != nil {
		return err
	}
	body.Stream = true
	var finish string
	input := client.Input{Body: body}
	err = g.calls.Watch(ctx, operation, input, silence, func(name string, data []byte) error {
		var event struct {
			Text   string `json:"text"`
			Finish string `json:"finish_reason"`
		}
		if err := json.Unmarshal(data, &event); err != nil {
			return err
		}
		switch name {
		case "delta":
			return take(event.Text)
		case "done":
			finish = event.Finish
			return errDone
		}
		return errTool
	})
	if !errors.Is(err, errDone) {
		return meaning(err)
	}
	if err := complete(finish); err != nil {
		return broken(err)
	}
	return nil
}

// complete returns an error for an answer that the model did not finish.
func complete(finish string) error {
	if finish != finished {
		return fmt.Errorf("the answer ended with %.32q", finish)
	}
	return nil
}

// read adds the text of a message, which is one text or a list of parts.
func read(content jsontext.Value, into *strings.Builder) error {
	if content.Kind() == '"' {
		var text string
		err := json.Unmarshal(content, &text)
		into.WriteString(text)
		return err
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(content, &parts); err != nil {
		return err
	}
	for _, part := range parts {
		if part.Type != "text" {
			return errKind
		}
		into.WriteString(part.Text)
	}
	return nil
}

// broken is an answer that nobody can use.
func broken(err error) error { return &answers.Failure{Part: answers.Model, Cause: err} }

// meaning returns what an error of K10 means for an answer.
func meaning(err error) error {
	if received, answered := client.Received(err); answered {
		switch {
		case received.HasReason("forbidden.no_model"):
			return fmt.Errorf("%w: %w", answers.ErrNoModel, err)
		case received.HasReason("forbidden.budget"):
			return &answers.Failure{Part: answers.Budget, Cause: err}
		}
	}
	return failures.Of(answers.Model, err)
}
