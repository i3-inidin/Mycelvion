// Calls for vectors (K10 LLD 2).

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
