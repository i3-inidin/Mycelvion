// Definitions of limits (K16 LLD 4.1; operations listLimits, createLimit, changeLimit and deleteLimit).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/limits"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
)

// provenLimit proves a change of a limit and answers the request, as provenBudget does for a budget.
type provenLimit = func(ctx context.Context, changed limits.Limit) (*server.Answer, error)

// LimitBook keeps the limits of the areas; postgres.Ledger does.
type LimitBook interface {
	LimitsIn(ctx context.Context, area wire.Area) ([]limits.Limit, error)
	CreateLimit(
		ctx context.Context, request *server.Request, wanted limits.Limit, prove provenLimit,
	) (*server.Answer, error)
	ChangeLimit(
		ctx context.Context, request *server.Request, change limits.Change, prove provenLimit,
	) (*server.Answer, error)
	DeleteLimit(
		ctx context.Context, request *server.Request, area wire.Area, id wire.ID, prove provenLimit,
	) (*server.Answer, error)
}

// Definitions returns the handlers of the administration of limits.
func Definitions(book LimitBook, rights Rights, proofs Proofs) server.Handlers {
	answers := &definitionAnswers{book, rights, proofs}
	return server.Handlers{
		"listLimits": answers.list, "createLimit": answers.create,
		"changeLimit": answers.change, "deleteLimit": answers.remove,
	}
}

// definitionAnswers answers the operations on definitions of limits.
type definitionAnswers struct {
	book   LimitBook
	rights Rights
	proofs Proofs
}

// limit is Limit of the contract.
type limit struct {
	ID      wire.ID        `json:"id,omitzero"`
	Area    wire.Area      `json:"area"`
	Name    string         `json:"name"`
	Unit    limits.Unit    `json:"unit"`
	Maximum int64          `json:"maximum"`
	Period  periods.Length `json:"period"`
	Key     []limits.Key   `json:"key"`
}

// list answers listLimits.
func (a *definitionAnswers) list(ctx context.Context, request *server.Request) (*server.Answer, error) {
	area := request.Call.Token.Area
	if err := require(ctx, a.rights, readCosts, area); err != nil {
		return nil, err
	}
	found, err := a.book.LimitsIn(ctx, area)
	if err != nil {
		return nil, err
	}
	list := make([]limit, len(found))
	for index, each := range found {
		list[index] = limit(each)
	}
	return server.JSON(http.StatusOK, list), nil
}

// create answers createLimit.
func (a *definitionAnswers) create(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted limit
	if err := read(request, &wanted); err != nil {
		return nil, err
	}
	if err := require(ctx, a.rights, manageCosts, wanted.Area); err != nil {
		return nil, err
	}
	wanted.ID = wire.NewID()
	if err := limits.Limit(wanted).Check(); err != nil {
		return nil, refusal(err)
	}
	answer, err := a.book.CreateLimit(ctx, request, limits.Limit(wanted), a.proving("created", http.StatusCreated))
	return answer, refusal(err)
}

// change answers changeLimit.
func (a *definitionAnswers) change(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted struct {
		Maximum int64 `json:"maximum"`
	}
	if err := read(request, &wanted); err != nil {
		return nil, err
	}
	area := request.Call.Token.Area
	if err := require(ctx, a.rights, manageCosts, area); err != nil {
		return nil, err
	}
	change := limits.Change{Area: area, ID: wire.ID(request.Path["limit"]), Maximum: wanted.Maximum}
	answer, err := a.book.ChangeLimit(ctx, request, change, a.proving("changed", http.StatusOK))
	return answer, refusal(err)
}

// remove answers deleteLimit.
func (a *definitionAnswers) remove(ctx context.Context, request *server.Request) (*server.Answer, error) {
	area := request.Call.Token.Area
	if err := require(ctx, a.rights, manageCosts, area); err != nil {
		return nil, err
	}
	id := wire.ID(request.Path["limit"])
	answer, err := a.book.DeleteLimit(ctx, request, area, id, a.proving("deleted", http.StatusNoContent))
	return answer, refusal(err)
}

// proving returns what proves a change of a limit and answers with a status.
func (a *definitionAnswers) proving(change string, status int) provenLimit {
	return func(ctx context.Context, changed limits.Limit) (*server.Answer, error) {
		if err := prove(ctx, a.proofs, "k16.limit-definition", changed.Proof(change)); err != nil {
			return nil, err
		}
		if status == http.StatusNoContent {
			return server.Empty(status), nil
		}
		return server.JSON(status, limit(changed)), nil
	}
}
