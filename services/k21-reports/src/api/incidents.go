// The operations on incidents (K21 LLD 2.4).

package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

const (
	// standardPage is the number of items in a page when nobody asks for another one.
	standardPage = 100
	// builder is K08, which tests an agent again with the signals of an incident.
	builder = "k08"
)

// errNobody is the cause of a refusal that only the log has.
var errNobody = errors.New("only K08 reads an incident without a person")

// person returns who is behind a token.
func person(token *callctx.Token) desk.Person {
	return desk.Person{ID: token.Subject, Area: token.Area}
}

// pageSize returns how many items a page has. The contract has checked the number already.
func pageSize(query url.Values) (int, error) {
	if !query.Has("limit") {
		return standardPage, nil
	}
	return strconv.Atoi(query.Get("limit"))
}

// listIncidents answers with a page of incidents.
func (a *Answers) listIncidents(ctx context.Context, request *server.Request) (*server.Answer, error) {
	query := request.Query
	limit, err := pageSize(query)
	if err != nil {
		return nil, err
	}
	found, err := a.desk.Incidents(ctx, person(request.Call.Token), desk.Filter{
		State: incidents.State(query.Get("state")), Severity: rules.Severity(query.Get("severity")),
		Kind: signals.Kind(query.Get("kind")), Agent: wire.Pseudonym(query.Get("agent")),
		Tool: query.Get("tool"), After: wire.ID(query.Get("after")), Limit: limit,
	})
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, found), nil
}

// getIncident answers with one incident, to a person or to K08 on its own account. Any other component
// asks for somebody: K03 has to decide about them.
func (a *Answers) getIncident(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var by *desk.Person
	switch {
	case request.Call.Token != nil:
		by = new(person(request.Call.Token))
	case request.Call.Caller != builder:
		return nil, Catalogue.New("forbidden.denied", problem.WithCause(errNobody))
	default:
		if err := a.current(ctx); err != nil {
			return nil, err
		}
	}
	found, err := a.desk.Incident(ctx, by, wire.ID(request.Path["incident"]))
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, found), nil
}

// revalidateIncident sends the agent of an incident to its tests again.
func (a *Answers) revalidateIncident(ctx context.Context, request *server.Request) (*server.Answer, error) {
	return a.change(ctx, request, http.StatusAccepted, func(book desk.Book) (any, error) {
		return a.desk.Revalidate(ctx, book, person(request.Call.Token), wire.ID(request.Path["incident"]))
	})
}

// updateIncident acknowledges or closes an incident.
func (a *Answers) updateIncident(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted incidents.Handling
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	return a.change(ctx, request, http.StatusOK, func(book desk.Book) (any, error) {
		return a.desk.Handle(ctx, book, person(request.Call.Token), wire.ID(request.Path["incident"]), wanted)
	})
}
