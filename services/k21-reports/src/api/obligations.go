// The operation on obligations (K21 LLD 2.3).

package api

import (
	"cmp"
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/obligations"
)

// listObligations answers with what has to be done, the most urgent first.
func (a *Answers) listObligations(ctx context.Context, request *server.Request) (*server.Answer, error) {
	limit, err := pageSize(request.Query)
	if err != nil {
		return nil, err
	}
	state := cmp.Or(obligations.State(request.Query.Get("state")), obligations.Open)
	found, err := a.desk.Obligations(ctx, person(request.Call.Token), state, limit)
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, found), nil
}
