// The models that a caller may use (K10 LLD 2 and 3.1).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

// models answers what may be used.
type models struct {
	entries Entries
	router  *routing.Router
}

// Models returns the handler for the view of the catalogue that a caller has.
func Models(entries Entries, router *routing.Router) server.Handlers {
	return server.Handlers{"listUsableModels": (&models{entries, router}).listUsable}
}

// summary is a model as a caller sees it (ModelSummary in the contract).
type summary struct {
	ID              string             `json:"id"`
	Provider        string             `json:"provider"`
	Capabilities    []string           `json:"capabilities"`
	ContextWindow   int                `json:"context_window"`
	MaxOutputTokens int                `json:"max_output_tokens,omitzero"`
	Location        string             `json:"location"`
	Quality         map[string]float64 `json:"quality,omitzero"`
}

// listUsable returns the models that the person or agent may use for a data class.
func (m *models) listUsable(ctx context.Context, request *server.Request) (*server.Answer, error) {
	token := request.Call.Token
	view, err := m.entries.Read(ctx, token.Area)
	if err != nil {
		return nil, err
	}
	offers, _, err := m.router.Usable(ctx, view, routing.Call{
		Task: request.Query.Get("task"), DataClass: request.Query.Get("data_class"),
		Area: token.Area, Person: token.Subject,
	})
	if err != nil {
		return nil, err
	}
	usable := make([]summary, len(offers))
	for index, offer := range offers {
		usable[index] = summary{
			ID: offer.Model.ID, Provider: offer.Provider.ID, Capabilities: offer.Model.Capabilities,
			ContextWindow: offer.Model.ContextWindow, MaxOutputTokens: offer.Model.MaxOutputTokens,
			Location: offer.Provider.Location, Quality: offer.Model.Quality,
		}
	}
	return server.JSON(http.StatusOK, usable), nil
}
