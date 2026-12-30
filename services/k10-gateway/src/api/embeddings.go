// Calls to models: who asks, for which data, and with which answer (K10 LLD 2).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

// desk takes the calls to models.
type desk struct {
	entries Entries
	engine  *calls.Engine
	gate    server.Gate
}

// Calls returns the handlers that call models. A halt that the gate reports ends a call that is under
// way.
func Calls(entries Entries, engine *calls.Engine, gate server.Gate) server.Handlers {
	return server.Handlers{"embed": (&desk{entries, engine, gate}).embed}
}

// embeddingRequest is EmbeddingRequest in the contract, embeddingResult is its answer.
type (
	embeddingRequest struct {
		Inputs    []string `json:"inputs"`
		DataClass string   `json:"data_class"`
		Model     string   `json:"model"`
	}
	embeddingResult struct {
		Model      string           `json:"model"`
		Provider   string           `json:"provider"`
		Dimensions int              `json:"dimensions"`
		Vectors    [][]float32      `json:"vectors"`
		Usage      calls.Usage      `json:"usage"`
		Evidence   wire.EvidenceRef `json:"evidence"`
	}
)

// embed returns vectors for texts. The model takes each text for itself, so only the longest one has
// to fit into it.
func (d *desk) embed(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted embeddingRequest
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	call := routing.Call{Task: "embed", DataClass: wanted.DataClass}
	if wanted.Model != "" {
		call.Hint = catalogue.Fixed + wanted.Model
	}
	for _, text := range wanted.Inputs {
		tokens := routing.Tokens(len(text), 0)
		call.Input, call.Longest = call.Input+tokens, max(call.Longest, tokens)
	}
	plan, err := d.plan(ctx, request, call)
	if err != nil {
		return nil, err
	}
	ctx, end := server.WhileOpen(ctx, d.gate, request.Call)
	defer end()
	vectors, done, err := d.engine.Embed(ctx, plan, wanted.Inputs)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, embeddingResult{
		done.Model, done.Provider, len(vectors[0]), vectors, done.Usage, done.Evidence,
	}), nil
}

// plan chooses the models for a call of the person behind it. The call of an agent is a step of its
// task plan, which K10 cannot check yet.
func (d *desk) plan(ctx context.Context, request *server.Request, call routing.Call) (*calls.Plan, error) {
	token := request.Call.Token
	if _, agent := token.Agent(); agent {
		return nil, Catalogue.New("unavailable.not_built")
	}
	call.Area, call.Person = token.Area, token.Subject
	canonical, err := wire.CanonicalJSON(request.Body)
	if err != nil {
		return nil, err
	}
	view, err := d.entries.Read(ctx, token.Area)
	if err != nil {
		return nil, err
	}
	return d.engine.Plan(ctx, view, call, wire.SHA256(canonical))
}
