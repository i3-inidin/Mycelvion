// What the answers to all operations have in common: who asks, how a change is carried out, and how a
// refusal becomes an error of the contract.

package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
)

// standardPage is the number of items in a page when nobody asks for another one.
const standardPage = 100

// Changes carries out requests that change something.
type Changes interface {
	// Once runs the work of a request, everything of it or nothing. When the same request comes again, it
	// returns the first answer.
	Once(
		ctx context.Context, request *server.Request, work func(book drafts.Book) (*server.Answer, error),
	) (*server.Answer, error)
}

// Answers answers the contract k08.builder.v1.
type Answers struct {
	drafts  *drafts.Drafts
	changes Changes
}

// New returns the answers.
func New(rules *drafts.Drafts, changes Changes) *Answers {
	return &Answers{drafts: rules, changes: changes}
}

// Handlers returns the operations that are built.
func (a *Answers) Handlers() server.Handlers {
	return server.Handlers{
		"listDrafts": a.listDrafts, "createDraft": a.createDraft, "getDraft": a.getDraft,
		"updateDraft": a.updateDraft, "deleteDraft": a.deleteDraft,
		"getSuite": a.getSuite, "putSuite": a.putSuite,
	}
}

// person returns who is behind a token.
func person(token *callctx.Token) entries.Person {
	return entries.Person{ID: token.Subject, Area: token.Area}
}

// change carries out a request that changes something and answers with what the work returns.
func (a *Answers) change(
	ctx context.Context, request *server.Request, status int, work func(book drafts.Book) (any, error),
) (*server.Answer, error) {
	answer, err := a.changes.Once(ctx, request, func(book drafts.Book) (*server.Answer, error) {
		made, err := work(book)
		if err != nil {
			return nil, err
		}
		if made == nil {
			return server.Empty(status), nil
		}
		return server.JSON(status, made), nil
	})
	if err != nil {
		return nil, explain(err)
	}
	return answer, nil
}

// found answers a question with what somebody may read, or with the error.
func found(answer any, err error) (*server.Answer, error) {
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, answer), nil
}

// explain makes a problem of a refusal. Every other error stays as it is.
func explain(err error) error {
	if refused, is := errors.AsType[*refusal.Refusal](err); is {
		return Catalogue.New(string(refused.Reason), problem.WithDetail(refused.Detail), problem.WithCause(refused))
	}
	if denied, is := errors.AsType[*refusal.Denial](err); is {
		return Catalogue.New("forbidden.denied", problem.WithEvidence(denied.Evidence), problem.WithCause(denied))
	}
	return err
}

// pageSize returns how many items a page has. The contract has checked the number already.
func pageSize(query url.Values) (int, error) {
	if !query.Has("limit") {
		return standardPage, nil
	}
	return strconv.Atoi(query.Get("limit"))
}

// revision returns the revision of the draft on which a change is based. The contract has checked its form.
func revision(request *server.Request) (int, error) {
	return strconv.Atoi(strings.Trim(request.Header.Get("If-Match"), `"`))
}
