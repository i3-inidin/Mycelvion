// The operations on admissions (K04 LLD 3 and 3.4).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// requestAdmission proposes the admission of a version.
func (a *Answers) requestAdmission(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted registry.NewAdmission
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	return a.change(ctx, request, http.StatusCreated, func(book registry.Book, by registry.Person) (any, error) {
		return a.registry.Request(ctx, book, by, wanted)
	})
}

// decideAdmission admits or rejects what somebody else has asked for.
func (a *Answers) decideAdmission(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var decision registry.Decision
	if err := request.Decode(&decision); err != nil {
		return nil, err
	}
	return a.change(ctx, request, http.StatusOK, func(book registry.Book, by registry.Person) (any, error) {
		return a.registry.Decide(ctx, book, by, wire.ID(request.Path["admission"]), decision)
	})
}

// changeAdmissionState suspends, restores or revokes an admission.
func (a *Answers) changeAdmissionState(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted registry.StateChange
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	return a.change(ctx, request, http.StatusOK, func(book registry.Book, by registry.Person) (any, error) {
		return a.registry.ChangeState(ctx, book, by, wire.ID(request.Path["admission"]), wanted)
	})
}

// listAdmissions answers with a page of admissions.
func (a *Answers) listAdmissions(ctx context.Context, request *server.Request) (*server.Answer, error) {
	query := request.Query
	limit, err := pageSize(query, standardPage)
	if err != nil {
		return nil, err
	}
	found, err := a.registry.Admissions(ctx, person(request.Call.Token), registry.AdmissionFilter{
		Entry: wire.ID(query.Get("entry")), State: registry.AdmissionState(query.Get("state")),
		After: wire.ID(query.Get("after")), Limit: limit,
	})
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, found), nil
}

// getAdmission answers with one admission.
func (a *Answers) getAdmission(ctx context.Context, request *server.Request) (*server.Answer, error) {
	id := wire.ID(request.Path["admission"])
	found, err := a.registry.Admission(ctx, person(request.Call.Token), id)
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, found), nil
}
