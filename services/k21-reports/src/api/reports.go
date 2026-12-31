// The operation with which people report something (K21 LLD 1).

package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
)

// errNoPerson is the cause of a refusal that only the log has.
var errNoPerson = errors.New("only people report; what an agent does is a signal by itself")

// reportBehaviour takes the report of a person.
func (a *Answers) reportBehaviour(ctx context.Context, request *server.Request) (*server.Answer, error) {
	token := request.Call.Token
	if _, agent := token.Agent(); agent || !token.Subject.IsPerson() {
		return nil, Catalogue.New("forbidden.denied", problem.WithCause(errNoPerson))
	}
	var report desk.Report
	if err := request.Decode(&report); err != nil {
		return nil, err
	}
	filed := a.intake.File(ctx, token.Subject, report)
	return a.change(ctx, request, http.StatusCreated, func(book desk.Book) (any, error) {
		id, err := a.intake.Report(ctx, book, filed)
		return map[string]wire.ID{"id": id}, err
	})
}
