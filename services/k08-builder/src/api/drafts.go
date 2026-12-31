// The operations on drafts and their test sets (K08 LLD 2 and 3).

package api

import (
	"context"
	"encoding/json/jsontext"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/revalidations"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/templates"
)

// draftID returns the draft that a request is about.
func draftID(request *server.Request) wire.ID {
	return wire.ID(request.Path["draft"])
}

// listTemplates answers with everything that a draft can begin with besides a version.
func (a *Answers) listTemplates(context.Context, *server.Request) (*server.Answer, error) {
	return server.JSON(http.StatusOK, templates.All()), nil
}

// listDrafts answers with a page of drafts.
func (a *Answers) listDrafts(ctx context.Context, request *server.Request) (*server.Answer, error) {
	limit, err := pageSize(request.Query)
	if err != nil {
		return nil, err
	}
	entry, after := wire.ID(request.Query.Get("entry")), wire.ID(request.Query.Get("after"))
	return found(a.Drafts.List(ctx, entry, after, limit))
}

// createDraft begins a draft.
func (a *Answers) createDraft(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted drafts.New
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	by, key := person(request.Call.Token), request.Header.Get("Idempotency-Key")
	return a.change(ctx, request, http.StatusCreated, func(book revalidations.Book) (any, error) {
		return a.Drafts.Create(ctx, book, by, key, wanted)
	})
}

// getDraft answers with one draft.
func (a *Answers) getDraft(ctx context.Context, request *server.Request) (*server.Answer, error) {
	return found(a.Drafts.Draft(ctx, draftID(request)))
}

// updateDraft replaces the definition of a draft.
func (a *Answers) updateDraft(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted struct {
		Manifest jsontext.Value `json:"manifest"`
	}
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	based, err := revision(request)
	if err != nil {
		return nil, err
	}
	return a.change(ctx, request, http.StatusOK, func(book revalidations.Book) (any, error) {
		return a.Drafts.Change(ctx, book, draftID(request), based, wanted.Manifest)
	})
}

// deleteDraft removes a draft.
func (a *Answers) deleteDraft(ctx context.Context, request *server.Request) (*server.Answer, error) {
	return a.change(ctx, request, http.StatusNoContent, func(book revalidations.Book) (any, error) {
		return nil, a.Drafts.Delete(ctx, book, draftID(request))
	})
}

// getSuite answers with the test set of a draft.
func (a *Answers) getSuite(ctx context.Context, request *server.Request) (*server.Answer, error) {
	return found(a.Drafts.Suite(ctx, draftID(request)))
}

// putSuite replaces the test set of a draft.
func (a *Answers) putSuite(ctx context.Context, request *server.Request) (*server.Answer, error) {
	suite, err := suites.Read(request.Body)
	if err != nil {
		return nil, explain(err)
	}
	based, err := revision(request)
	if err != nil {
		return nil, err
	}
	return a.change(ctx, request, http.StatusOK, func(book revalidations.Book) (any, error) {
		return a.Drafts.ChangeSuite(ctx, book, draftID(request), based, suite)
	})
}
