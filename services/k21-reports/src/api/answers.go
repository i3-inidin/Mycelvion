// What the answers to all operations have in common: how a change is carried out, and how a refusal
// becomes an error of the contract.

package api

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
)

// Changes carries out requests that change something.
type Changes interface {
	// Once runs the work of a request, everything of it or nothing. When the same request comes again,
	// it returns the first answer.
	Once(
		ctx context.Context, request *server.Request, work func(book desk.Book) (*server.Answer, error),
	) (*server.Answer, error)
}

// Answers answers the contract k21.incidents.v1.
type Answers struct {
	desk     *desk.Desk
	intake   *desk.Intake
	changes  Changes
	requests Requests
	current  func(ctx context.Context) error
}

// New returns the answers. The check says whether K02's list of what is cut off still counts; only a
// request without a token needs it.
func New(
	work *desk.Desk, intake *desk.Intake, changes Changes, requests Requests,
	current func(ctx context.Context) error,
) *Answers {
	return &Answers{desk: work, intake: intake, changes: changes, requests: requests, current: current}
}

// Handlers returns the operations that are built.
func (a *Answers) Handlers() server.Handlers {
	return server.Handlers{
		"listIncidents": a.listIncidents, "getIncident": a.getIncident, "updateIncident": a.updateIncident,
		"revalidateIncident": a.revalidateIncident, "listObligations": a.listObligations,
		"reportBehaviour": a.reportBehaviour, "listRules": a.listRules, "proposeRule": a.proposeRule,
		"exportIncidents": a.exportIncidents,
	}
}

// change carries out a request and answers with what the work returns.
func (a *Answers) change(
	ctx context.Context, request *server.Request, status int, work func(book desk.Book) (any, error),
) (*server.Answer, error) {
	answer, err := a.changes.Once(ctx, request, func(book desk.Book) (*server.Answer, error) {
		made, err := work(book)
		if err != nil {
			return nil, err
		}
		return server.JSON(status, made), nil
	})
	if err != nil {
		return nil, explain(err)
	}
	return answer, nil
}

// explain makes a problem of a refusal. Every other error stays as it is.
func explain(err error) error {
	var refusal *desk.Refusal
	var denial *desk.Denial
	switch {
	case errors.As(err, &refusal):
		return Catalogue.New(string(refusal.Reason), problem.WithDetail(refusal.Detail), problem.WithCause(refusal))
	case errors.As(err, &denial):
		return Catalogue.New("forbidden.denied", problem.WithEvidence(denial.Evidence), problem.WithCause(denial))
	}
	return err
}
