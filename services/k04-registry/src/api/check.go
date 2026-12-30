// The question of components whether something may run (K04 LLD 3.1).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// checkAdmission answers a component on its own account.
func (a *Answers) checkAdmission(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := a.current(ctx); err != nil {
		return nil, err
	}
	query := request.Query
	asked := registry.Question{
		Kind: registry.Kind(query.Get("kind")), Subject: query.Get("subject"), Area: wire.Area(query.Get("area")),
	}
	if query.Has("version") {
		number, err := registry.ParseNumber(query.Get("version"))
		if err != nil {
			return nil, err
		}
		asked.Number = &number
	}
	found, err := a.registry.Check(ctx, asked)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, found), nil
}
