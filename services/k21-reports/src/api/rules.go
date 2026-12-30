// The operations on rules (K21 LLD 2.1).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
)

// listRules answers with the rules in force.
func (a *Answers) listRules(ctx context.Context, _ *server.Request) (*server.Answer, error) {
	found, err := a.desk.Rules(ctx)
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, found), nil
}

// proposeRule lets a rule of a person watch.
func (a *Answers) proposeRule(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted rules.Rule
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	return a.change(ctx, request, http.StatusCreated, func(book desk.Book) (any, error) {
		return a.desk.Propose(ctx, book, wanted)
	})
}
